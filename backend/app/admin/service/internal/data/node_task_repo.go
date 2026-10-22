package data

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/nodetask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/agentproto"
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"slices"

	"google.golang.org/protobuf/types/known/timestamppb"
)

type NodeTaskRepo struct {
	Agents *NodeAgentRepo
	System *SystemRepo
	Wakeup biz.AgentWakeup
}

func nodeTaskResultAAD(nodeID, id uint64) string {
	return fmt.Sprintf("master:node-task-result:%d:%d", nodeID, id)
}
func (r *NodeTaskRepo) DesiredVersion(ctx context.Context, id uint64) (uint64, error) {
	return r.Agents.DesiredVersion(ctx, id)
}

// Queue is called by real domain producers inside the master, never a generic machine create API. / 持久任务共用 outbox。
func (r *NodeTaskRepo) Queue(ctx context.Context, nodeID uint64, key, kind string, payload []byte, opts biz.TaskOptions) (id uint64, err error) {
	if !biz.ValidNodeID(nodeID) || key == "" || len(key) > 200 || !slices.Contains(agentproto.TaskTypes, kind) || len(payload) > agentproto.MaxBodyBytes/2 {
		return 0, biz.AgentError("INVALID_REQUEST")
	}
	if err = biz.GuardBusiness(ctx, r.System.License); err != nil {
		return 0, err
	}
	err = r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.System.License != nil {
			if e := r.System.License.CheckWriteClient(ctx, tx.Client()); e != nil {
				return e
			}
		}
		if e := r.System.lock(ctx, tx, "agent-task:"+key); e != nil {
			return e
		}
		existing, e := tx.Outbox.Query().Where(outbox.EventKeyEQ(key)).Only(ctx)
		if e == nil {
			meta, e := tx.NodeTask.Get(ctx, existing.ID)
			if e != nil {
				return e
			}
			prior, e := r.System.secrets.Open("master:system-outbox:"+key, existing.PayloadCiphertext)
			if e != nil {
				return e
			}
			defer clear(prior)
			if meta.NodeID != nodeID || meta.Type != kind || !hmac.Equal(payload, prior) {
				return biz.AgentError("RESULT_CONFLICT")
			}
			id = existing.ID
			return nil
		}
		if !ent.IsNotFound(e) {
			return e
		}
		if _, e = r.Agents.active(ctx, tx.Client(), nodeID, true); e != nil {
			return e
		}
		enabled, e := nodeAllowsTasks(ctx, tx.Client(), nodeID)
		if e != nil {
			return e
		}
		if !enabled {
			return biz.AgentError("NOT_FOUND")
		}
		sealed, e := r.System.secrets.Seal("master:system-outbox:"+key, payload)
		if e != nil {
			return e
		}
		row, e := tx.Outbox.Create().SetType(biz.NodeTaskOutboxType).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Agents.Store.Now()).Save(ctx)
		if e != nil {
			return e
		}
		opts.ResourceType = "node"
		opts.ResourceID = fmt.Sprint(nodeID)
		if e = RecordSystemTaskTx(ctx, tx, row, opts); e != nil {
			return e
		}
		if e = tx.NodeTask.Create().SetID(row.ID).SetOutboxID(row.ID).SetNodeID(nodeID).SetType(kind).Exec(ctx); e != nil {
			return e
		}
		id = row.ID
		return nil
	})
	if err == nil && r.Wakeup != nil {
		err = r.Wakeup.Notify(ctx, nodeID)
	}
	return id, err
}
func (r *NodeTaskRepo) ClaimNodeTask(ctx context.Context, nodeID uint64) (*pb.NodeTask, error) {
	if _, err := r.Agents.active(ctx, r.Agents.Store.client, nodeID, false); err != nil {
		return nil, err
	}
	now := r.Agents.Store.Now()
	job, err := r.System.claimTask(ctx, now, []string{biz.NodeTaskOutboxType}, nodeID)
	if err != nil || job == nil {
		return nil, err
	}
	meta, err := r.Agents.Store.client.NodeTask.Get(ctx, job.ID)
	if err != nil {
		return nil, err
	}
	if meta.NodeID != nodeID {
		return nil, biz.AgentError("NOT_FOUND")
	}
	row, err := r.Agents.Store.client.Outbox.Get(ctx, job.ID)
	if err != nil {
		return nil, err
	}
	payload, err := r.System.secrets.Open("master:system-outbox:"+row.EventKey, row.PayloadCiphertext)
	if err != nil {
		return nil, err
	}
	return &pb.NodeTask{Id: job.ID, Type: meta.Type, Payload: payload, LeaseRevision: job.Revision, LeaseUntil: timestamppb.New(now.Add(biz.TaskLease))}, nil
}
func (r *NodeTaskRepo) CompleteNodeTask(ctx context.Context, nodeID uint64, result *pb.TaskResultRequest) error {
	if agentproto.ValidateResult(result) != nil {
		return biz.AgentError("INVALID_REQUEST")
	}
	raw, err := agentproto.Encode(result)
	if err != nil {
		return err
	}
	defer clear(raw)
	hash := agentproto.CredentialHash(raw)
	ctx = biz.WithTaskLifecycle(ctx)
	return r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.Agents.active(ctx, tx.Client(), nodeID, true); e != nil {
			return e
		}
		row, e := taskRowLock(r.System.CustomerRepo, ctx, tx, result.Id)
		if ent.IsNotFound(e) {
			return biz.AgentError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		meta, e := tx.NodeTask.Query().Where(nodetask.IDEQ(result.Id), nodetask.NodeIDEQ(nodeID)).Only(ctx)
		if ent.IsNotFound(e) {
			return biz.AgentError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if meta.ResultRevision == result.LeaseRevision {
			if hmac.Equal([]byte(meta.ResultHash), []byte(hash)) {
				return nil
			}
			return biz.AgentError("RESULT_CONFLICT")
		}
		if meta.Type == "UPGRADE_AGENT" && result.Success {
			return biz.AgentError("INVALID_REQUEST")
		}
		now := r.Agents.Store.Now()
		if row.Status != outbox.StatusRUNNING || row.Revision != result.LeaseRevision || row.LeaseUntil == nil || !now.Before(*row.LeaseUntil) {
			return biz.AgentError("LEASE_LOST")
		}
		sealed, e := r.System.secrets.Seal(nodeTaskResultAAD(nodeID, result.Id), raw)
		if e != nil {
			return e
		}
		if e = tx.NodeTask.UpdateOneID(meta.ID).SetResultCiphertext(sealed).SetResultHash(hash).SetResultRevision(result.LeaseRevision).Exec(ctx); e != nil {
			return e
		}
		if meta.Type == "UPGRADE_AGENT" {
			return finishTaskState(ctx, tx, row, now, "FAILED", "UPGRADE_PREPARE_FAILED")
		}
		if !result.Success && result.ErrorCode == "UNSUPPORTED_TASK" {
			if e = tx.SystemTask.UpdateOneID(row.ID).AddFailures(1).Exec(ctx); e != nil {
				return e
			}
			if e = finishTaskState(ctx, tx, row, now, "FAILED", "UNSUPPORTED_TASK"); e != nil {
				return e
			}
			return r.System.queueTaskFailureAlert(ctx, tx, row.ID, now)
		}
		var runErr error
		if !result.Success {
			runErr = errors.New("NODE_TASK_FAILED")
		}
		if result.ErrorCode == "LICENSE_READ_ONLY" {
			runErr = &biz.TaskPaused{}
		}
		reason := ""
		if result.ErrorCode == "TASK_CANCELLED" {
			reason = "TASK_CANCELLED"
		}
		return r.System.finishTaskTx(ctx, tx, &biz.TaskJob{ID: row.ID, Revision: row.Revision, Kind: row.Type, Attempts: row.Attempts}, now, runErr, reason)
	})
}
