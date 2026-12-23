package data

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeeskey"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/esx"
	"github.com/google/uuid"
)

type NodeESKeyClient interface {
	EnsureNodeLogStreams(context.Context) error
	CreateNodeKey(context.Context, string) (*esx.NodeKey, error)
	RevokeNodeKeyName(context.Context, string) error
	NodeEndpoint() (string, []byte, error)
}

// NodeESKeyRepo uses the inventory lock for external-effect ordering as well as
// writes. Call outside an existing NodeRepo transaction. / R-NODE-02/03。
type NodeESKeyRepo struct {
	Store   *NodeRepo
	Secrets biz.SecretStore
	ES      NodeESKeyClient
}

type nodeESKeyJobContext struct{}

func WithNodeESKeyJob(ctx context.Context, job *biz.TaskJob) context.Context {
	if job == nil {
		return ctx
	}
	return context.WithValue(ctx, nodeESKeyJobContext{}, *job)
}

func (r *NodeESKeyRepo) checkJob(ctx context.Context, c *ent.Client) (*biz.TaskJob, error) {
	job, ok := ctx.Value(nodeESKeyJobContext{}).(biz.TaskJob)
	if !ok || job.ID == 0 || job.Revision == 0 || job.Kind != biz.NodeLifecycleTask {
		return nil, biz.CustomerError("TASK_LEASE_LOST")
	}
	row, e := c.Outbox.Get(ctx, job.ID)
	if e != nil {
		return nil, e
	}
	if row.Type != biz.NodeLifecycleTask || row.Revision != job.Revision || row.Status != outbox.StatusRUNNING || row.LeaseUntil == nil || !r.Store.Now().Before(*row.LeaseUntil) {
		return nil, biz.CustomerError("TASK_LEASE_LOST")
	}
	meta, e := c.SystemTask.Get(ctx, job.ID)
	if e != nil {
		return nil, e
	}
	if meta.CancelRequestedAt != nil {
		return nil, &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
	}
	return &job, nil
}

func NewNodeESKeyRepo(store *NodeRepo, secrets biz.SecretStore, client NodeESKeyClient) *NodeESKeyRepo {
	if concrete, ok := client.(*esx.Client); ok && concrete == nil {
		client = nil
	}
	return &NodeESKeyRepo{Store: store, Secrets: secrets, ES: client}
}

func NodeESKeyAAD(nodeID, generation uint64) string {
	return fmt.Sprintf("master:node-es-key:%d:%d", nodeID, generation)
}

func (r *NodeESKeyRepo) authorized(ctx context.Context, c *ent.Client, nodeID, operationID uint64) error {
	job, e := r.checkJob(ctx, c)
	if e != nil {
		return e
	}
	n, e := c.Node.Get(ctx, nodeID)
	if e != nil {
		return e
	}
	if n.DeletedAt != nil || n.Status == node.StatusDELETING {
		return biz.NodeError("NODE_INACTIVE")
	}
	op, e := c.NodeLifecycleOperation.Get(ctx, operationID)
	if e != nil || op == nil || op.TaskID != job.ID {
		return biz.CustomerError("TASK_LEASE_LOST")
	}
	return AuthorizeNodeLifecycleKey(ctx, c, nodeID, operationID, r.Store.Now())
}

// Ensure persists its exact recovery name before contacting ES. If an issuance
// response or DB commit is lost, retry invalidates every key under that intent
// before minting its replacement. Once ACTIVE, retry reuses its original secret.
func (r *NodeESKeyRepo) Ensure(ctx context.Context, nodeID, operationID uint64) error {
	if r.Store == nil || r.ES == nil || r.Secrets == nil || !biz.ValidNodeID(nodeID) || !biz.ValidNodeID(operationID) {
		return fmt.Errorf("ES_NODE_KEY_UNAVAILABLE")
	}
	var keyID uint64
	e := r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.authorized(ctx, tx.Client(), nodeID, operationID); e != nil {
			return e
		}
		prior, e := tx.NodeESKey.Query().Where(nodeeskey.OperationIDEQ(operationID)).Only(ctx)
		if e == nil {
			if prior.NodeID != nodeID || prior.Status == nodeeskey.StatusREVOKED {
				return fmt.Errorf("ES_NODE_KEY_OPERATION_STALE")
			}
			keyID = prior.ID
			return nil
		}
		if !ent.IsNotFound(e) {
			return e
		}
		generation := uint64(1)
		latest, e := tx.NodeESKey.Query().Where(nodeeskey.NodeIDEQ(nodeID)).Order(ent.Desc(nodeeskey.FieldGeneration)).First(ctx)
		if e == nil {
			if latest.Status != nodeeskey.StatusREVOKED || latest.Generation >= math.MaxInt64 {
				return fmt.Errorf("ES_NODE_KEY_PREVIOUS_NOT_REVOKED")
			}
			generation = latest.Generation + 1
		} else if !ent.IsNotFound(e) {
			return e
		}
		row, e := tx.NodeESKey.Create().SetNodeID(nodeID).SetOperationID(operationID).SetGeneration(generation).SetStableName(fmt.Sprintf("cdn-go-node-%d-%s", nodeID, uuid.NewString())).Save(ctx)
		if e == nil {
			keyID = row.ID
		}
		return e
	})
	if e != nil {
		return e
	}
	return r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.authorized(ctx, tx.Client(), nodeID, operationID); e != nil {
			return e
		}
		row, e := tx.NodeESKey.Get(ctx, keyID)
		if e != nil {
			return e
		}
		if row.Status == nodeeskey.StatusACTIVE {
			key, e := r.openKey(row)
			if key != nil {
				key.APIKey = ""
			}
			return e
		}
		if row.Status != nodeeskey.StatusCREATING {
			return fmt.Errorf("ES_NODE_KEY_OPERATION_STALE")
		}
		if e = r.ES.EnsureNodeLogStreams(ctx); e != nil {
			return e
		}
		if e = r.ES.RevokeNodeKeyName(ctx, row.StableName); e != nil {
			return e
		}
		key, e := r.ES.CreateNodeKey(ctx, row.StableName)
		if e != nil {
			return e
		}
		raw, e := json.Marshal(key)
		if e != nil {
			return e
		}
		defer clear(raw)
		sealed, e := r.Secrets.Seal(NodeESKeyAAD(nodeID, row.Generation), raw)
		key.APIKey = ""
		if e != nil {
			return fmt.Errorf("ES_NODE_KEY_ENCRYPTION_FAILED")
		}
		if r.Store.License != nil {
			if e = r.Store.License.CheckWriteClient(ctx, tx.Client()); e != nil {
				return e
			}
		}
		if e = r.authorized(ctx, tx.Client(), nodeID, operationID); e != nil {
			return e
		}
		if e = tx.NodeESKey.UpdateOne(row).SetStatus(nodeeskey.StatusACTIVE).SetKeyID(key.ID).SetCredentialCiphertext(sealed).Exec(ctx); e != nil {
			return e
		}
		return tx.NodeAgent.Update().Where(nodeagent.NodeIDEQ(nodeID)).SetEsAPIKeyID(key.ID).Exec(ctx)
	})
}

// Revoke only completes after ES readback. The DB retains history and encrypted
// material for rotation auditing, but Credential never serves a revoked record.
func (r *NodeESKeyRepo) Revoke(ctx context.Context, nodeID uint64) error {
	if r.Store == nil || !biz.ValidNodeID(nodeID) {
		return fmt.Errorf("ES_NODE_KEY_UNAVAILABLE")
	}
	return r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.authorizeRevocation(ctx, tx.Client(), nodeID); e != nil {
			return e
		}
		rows, e := tx.NodeESKey.Query().Where(nodeeskey.NodeIDEQ(nodeID), nodeeskey.StatusNEQ(nodeeskey.StatusREVOKED)).Order(ent.Asc(nodeeskey.FieldGeneration)).All(ctx)
		if e != nil {
			return e
		}
		for _, row := range rows {
			if r.ES == nil {
				return fmt.Errorf("ES_UNCONFIGURED")
			}
			if e = r.ES.RevokeNodeKeyName(ctx, row.StableName); e != nil {
				return e
			}
			if e = r.authorizeRevocation(ctx, tx.Client(), nodeID); e != nil {
				return e
			}
			if e = tx.NodeESKey.UpdateOne(row).SetStatus(nodeeskey.StatusREVOKED).Exec(ctx); e != nil {
				return e
			}
		}
		return tx.NodeAgent.Update().Where(nodeagent.NodeIDEQ(nodeID)).ClearEsAPIKeyID().Exec(ctx)
	})
}

func (r *NodeESKeyRepo) authorizeRevocation(ctx context.Context, c *ent.Client, nodeID uint64) error {
	job, e := r.checkJob(ctx, c)
	if e != nil {
		return e
	}
	op, e := c.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.TaskIDEQ(job.ID)).Only(ctx)
	if e != nil {
		return e
	}
	if op.Stage != "REVOKE_KEYS" || op.Status == nodelifecycleoperation.StatusDONE {
		return biz.LifecycleError("CONFLICT_STAGE")
	}
	subject := op.NodeID
	if op.Action == nodelifecycleoperation.ActionREPLACE {
		subject = op.SourceNodeID
	} else if op.Action != nodelifecycleoperation.ActionDELETE && op.Action != nodelifecycleoperation.ActionDISABLE {
		return biz.LifecycleError("CONFLICT_STAGE")
	}
	if subject != nodeID {
		return biz.LifecycleError("CONFLICT_STAGE")
	}
	n, e := c.Node.Get(ctx, nodeID)
	if e != nil {
		return e
	}
	if n.LifecycleOperationID != op.ID || n.DeletedAt != nil {
		return biz.LifecycleError("CONFLICT_STAGE")
	}
	return nil
}

// Credential is read-only and cannot mint a key, including under readonly license.
func (r *NodeESKeyRepo) Credential(ctx context.Context, nodeID uint64) (*agentpb.ESCredentialResponse, error) {
	if r.ES == nil {
		// No Elasticsearch in this deployment: a stable, explicit state instead of an internal error.
		return nil, biz.AgentError("ES_UNCONFIGURED")
	}
	if r.Store == nil || r.Secrets == nil || !biz.ValidNodeID(nodeID) {
		return nil, fmt.Errorf("ES_NODE_KEY_UNAVAILABLE")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	n, e := r.Store.client.Node.Query().Where(node.IDEQ(nodeID), node.StatusEQ(node.StatusENABLED), node.DeletedAtIsNil()).Only(ctx)
	if ent.IsNotFound(e) {
		// Not initialised or disabled: an expected state the Agent retries, not a server fault.
		return nil, biz.AgentError("ES_KEY_NOT_READY")
	}
	if e != nil || n == nil {
		return nil, fmt.Errorf("ES_NODE_KEY_NODE_INACTIVE")
	}
	row, e := r.Store.client.NodeESKey.Query().Where(nodeeskey.NodeIDEQ(nodeID), nodeeskey.StatusEQ(nodeeskey.StatusACTIVE)).Only(ctx)
	if e != nil {
		if ent.IsNotFound(e) {
			return nil, biz.AgentError("ES_KEY_NOT_READY")
		}
		return nil, fmt.Errorf("ES_NODE_KEY_NOT_READY")
	}
	key, e := r.openKey(row)
	if e != nil {
		return nil, e
	}
	url, ca, e := r.ES.NodeEndpoint()
	if e != nil {
		return nil, e
	}
	return &agentpb.ESCredentialResponse{Url: url, CaPem: ca, KeyId: key.ID, ApiKey: key.APIKey, Generation: row.Generation}, nil
}

func (r *NodeESKeyRepo) openKey(row *ent.NodeESKey) (*esx.NodeKey, error) {
	if row.CredentialCiphertext == nil || row.KeyID == nil {
		return nil, fmt.Errorf("ES_NODE_KEY_NOT_READY")
	}
	raw, e := r.Secrets.Open(NodeESKeyAAD(row.NodeID, row.Generation), *row.CredentialCiphertext)
	if e != nil {
		return nil, fmt.Errorf("ES_NODE_KEY_CIPHERTEXT_INVALID")
	}
	defer clear(raw)
	var key esx.NodeKey
	if json.Unmarshal(raw, &key) != nil || key.ID != *row.KeyID || key.Name != row.StableName || key.APIKey == "" {
		return nil, fmt.Errorf("ES_NODE_KEY_CIPHERTEXT_INVALID")
	}
	return &key, nil
}
