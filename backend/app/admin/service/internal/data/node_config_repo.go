package data

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/configblob"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeconfigversion"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/configbundle"
	appViewer "cdn-go/pkg/entgo/viewer"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// NodeConfigRepo shares inventory/license fencing and the single durable task lifecycle. / M3-03。
type NodeConfigRepo struct {
	Store   *NodeRepo
	System  *SystemRepo
	Signer  ed25519.PrivateKey
	Sources []ConfigSnapshotSource
}

func NewNodeConfigRepo(store *NodeRepo, system *SystemRepo, signer ed25519.PrivateKey) *NodeConfigRepo {
	return &NodeConfigRepo{Store: store, System: system, Signer: signer, Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}}}
}
func configStateRow(ctx context.Context, c *ent.Client, id uint64, locked bool) (*ent.ConfigState, error) {
	q := c.ConfigState.Query().Where(configstate.NodeIDEQ(id))
	if locked {
		q.ForUpdate()
	}
	return q.Only(ctx)
}

// RecordConfigChangeTx is called inside the domain transaction, including removal of an IP.
// Callers hold the common inventory fence; future domains must use the same write/snapshot fence.
func RecordConfigChangeTx(ctx context.Context, tx *ent.Tx, resource string, id uint64, reason string, nodes []uint64, now time.Time) error {
	_, err := recordConfigChangeGenerationTx(ctx, tx, resource, id, reason, nodes, now)
	return err
}

func recordConfigChangeGenerationTx(ctx context.Context, tx *ent.Tx, resource string, id uint64, reason string, nodes []uint64, now time.Time) (uint64, error) {
	ids := slices.Clone(nodes)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	event, err := tx.ChangeOutbox.Create().SetResourceType(resource).SetResourceID(strconv.FormatUint(id, 10)).SetReason(reason).SetNodeIds(ids).SetCreatedAt(now).Save(ctx)
	if err != nil {
		return 0, err
	}
	for _, nodeID := range ids {
		if !biz.ValidNodeID(nodeID) {
			return 0, biz.ConfigError("INVALID_TARGETS")
		}
		if err = tx.ConfigState.CreateBulk(tx.ConfigState.Create().SetNodeID(nodeID)).OnConflictColumns(configstate.FieldNodeID).DoNothing().Exec(ctx); err != nil {
			return 0, err
		}
		if err = tx.ConfigState.Update().Where(configstate.NodeIDEQ(nodeID)).SetRequestedGeneration(event.ID).SetStatus(configstate.StatusPENDING).SetLastError("").Exec(ctx); err != nil {
			return 0, err
		}
	}
	return event.ID, nil
}
func (r *NodeConfigRepo) DesiredVersion(ctx context.Context, id uint64) (uint64, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	n, e := nodeRow(ctx, r.Store.client, id)
	if e != nil {
		return 0, e
	}
	if n.Status != node.StatusENABLED {
		return 0, nil
	}
	s, e := configStateRow(ctx, r.Store.client, id, false)
	if ent.IsNotFound(e) {
		return 0, nil
	}
	if e != nil {
		return 0, e
	}
	return s.DesiredVersion, nil
}
func (r *NodeConfigRepo) RetryPublication(ctx context.Context, id uint64) error {
	if len(r.Signer) != ed25519.PrivateKeySize {
		return biz.ConfigError("SIGNING_UNCONFIGURED")
	}
	return r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := r.buildNode(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id), nodeagent.CredentialRevokedAtIsNil()).Only(ctx)
		if ent.IsNotFound(e) {
			return biz.ConfigError("NOT_READY")
		}
		if e != nil {
			return e
		}
		b, required, e := r.snapshotInputs(ctx, tx.Client(), n, configbundle.Keys{})
		if e != nil {
			return e
		}
		if configbundle.CheckCapabilities(b.SchemaVersion, required, a.Capabilities, a.SupportedSchemaVersions) != nil {
			return biz.ConfigError("CAPABILITY_UNSUPPORTED")
		}
		return RecordConfigChangeTx(ctx, tx, "node", n.ID, "RETRY", []uint64{n.ID}, r.Store.Now())
	})
}
func (r *NodeConfigRepo) buildNode(ctx context.Context, c *ent.Client, id uint64) (*ent.Node, error) {
	n, e := nodeRow(ctx, c, id)
	if e != nil {
		return nil, e
	}
	if n.Status != node.StatusENABLED || n.Type == nil {
		return nil, biz.ConfigError("NOT_READY")
	}
	return n, nil
}
func (r *NodeConfigRepo) GetPublication(ctx context.Context, id uint64) (*pb.ConfigPublication, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	n, e := nodeRow(ctx, r.Store.client, id)
	if e != nil {
		return nil, e
	}
	d := &pb.ConfigPublication{NodeId: id, Status: "SAVED", WaitingForInitialization: n.Status == node.StatusPENDING_INIT}
	a, e := r.Store.client.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id)).Only(ctx)
	if e == nil {
		d.Online = a.CredentialRevokedAt == nil && a.Online && a.LastHeartbeatAt != nil && !a.LastHeartbeatAt.Before(r.Store.Now().Add(-60*time.Second))
	} else if !ent.IsNotFound(e) {
		return nil, e
	}
	s, e := configStateRow(ctx, r.Store.client, id, false)
	if ent.IsNotFound(e) {
		return d, nil
	}
	if e != nil {
		return nil, e
	}
	d.DesiredVersion = s.DesiredVersion
	d.AppliedVersion = s.AppliedVersion
	d.Status = string(s.Status)
	d.LastError = s.LastError
	d.RequestedGeneration = s.RequestedGeneration
	d.BuiltGeneration = s.BuiltGeneration
	d.UpdatedAt = timestamppb.New(s.UpdatedAt)
	if s.DesiredVersion == 0 && n.Status != node.StatusENABLED {
		d.Status = "SAVED"
	}
	if s.RequestedGeneration > s.BuiltGeneration {
		key := fmt.Sprintf("config-build:%d:%d", id, s.RequestedGeneration)
		task, err := r.Store.client.Outbox.Query().Where(outbox.EventKeyEQ(key)).Only(ctx)
		if err == nil && (task.Status == outbox.StatusCANCELLED || task.Status == outbox.StatusFAILED) {
			d.Status = "FAILED"
			d.LastError = task.LastError
		}
		if err != nil && !ent.IsNotFound(err) {
			return nil, err
		}
	}
	if s.DesiredVersion != 0 {
		v, e := r.Store.client.NodeConfigVersion.Query().Where(nodeconfigversion.NodeIDEQ(id), nodeconfigversion.VersionEQ(s.DesiredVersion)).Only(ctx)
		if e != nil {
			return nil, e
		}
		d.BlobSha256 = v.BlobSha256
	}
	return d, nil
}

// Merge fixes a two-second window from its first committed event; continuous edits cannot starve it.
func (r *NodeConfigRepo) Merge(ctx context.Context) error {
	return r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		now := r.Store.Now()
		if e := r.queueDailyKeys(ctx, tx, now); e != nil {
			return e
		}
		first, e := tx.ChangeOutbox.Query().Where(changeoutbox.MergedAtIsNil()).Order(changeoutbox.ByCreatedAt(), changeoutbox.ByID()).First(ctx)
		if ent.IsNotFound(e) {
			return nil
		}
		if e != nil {
			return e
		}
		cutoff := first.CreatedAt.Add(2 * time.Second)
		if now.Before(cutoff) {
			return nil
		}
		events, e := tx.ChangeOutbox.Query().Where(changeoutbox.MergedAtIsNil(), changeoutbox.CreatedAtLTE(cutoff)).Order(changeoutbox.ByID()).All(ctx)
		if e != nil {
			return e
		}
		targets := map[uint64]uint64{}
		eventIDs := []uint64{}
		for _, event := range events {
			eventIDs = append(eventIDs, event.ID)
			for _, id := range event.NodeIds {
				targets[id] = max(targets[id], event.ID)
			}
		}
		ids := []uint64{}
		for id := range targets {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		tasks := []uint64{}
		for _, id := range ids {
			// Initialization/enabling is a separate M3-07 state machine and explicitly creates its first intent.
			eligible, e := tx.Node.Query().Where(node.IDEQ(id), node.DeletedAtIsNil(), node.StatusEQ(node.StatusENABLED), node.TypeNotNil()).Exist(ctx)
			if e != nil {
				return e
			}
			if !eligible {
				continue
			}
			in := biz.ConfigBuildInput{NodeID: id, Generation: targets[id]}
			key := fmt.Sprintf("config-build:%d:%d", id, in.Generation)
			raw, e := json.Marshal(in)
			if e != nil {
				return e
			}
			sealed, e := r.System.secrets.Seal("master:system-outbox:"+key, raw)
			if e != nil {
				return e
			}
			row, e := tx.Outbox.Create().SetType(biz.ConfigBuildTask).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(now).Save(ctx)
			if e != nil {
				return e
			}
			if e = RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{Name: "CONFIG_BUILD", ResourceType: "node", ResourceID: strconv.FormatUint(id, 10)}); e != nil {
				return e
			}
			tasks = append(tasks, row.ID)
		}
		return tx.ChangeOutbox.Update().Where(changeoutbox.IDIn(eventIDs...)).SetMergedAt(now).SetTaskIds(tasks).Exec(ctx)
	})
}
func (r *NodeConfigRepo) queueDailyKeys(ctx context.Context, tx *ent.Tx, now time.Time) error {
	day := now.UTC().Format("2006-01-02")
	states, e := tx.ConfigState.Query().Where(configstate.KeyDayNEQ(day), configstate.DesiredVersionGT(0)).All(ctx)
	if e != nil {
		return e
	}
	for _, s := range states {
		if s.RequestedGeneration > s.BuiltGeneration {
			continue
		}
		enabled, e := tx.Node.Query().Where(node.IDEQ(s.NodeID), node.DeletedAtIsNil(), node.StatusEQ(node.StatusENABLED)).Exist(ctx)
		if e != nil {
			return e
		}
		if !enabled {
			continue
		}
		if e = RecordConfigChangeTx(ctx, tx, "node", s.NodeID, "DAILY_KEYS", []uint64{s.NodeID}, now); e != nil {
			return e
		}
	}
	return nil
}
func (r *NodeConfigRepo) Build(ctx context.Context, job *biz.TaskJob, in biz.ConfigBuildInput) (id uint64, err error) {
	if !biz.ValidNodeID(in.NodeID) || !biz.ValidNodeID(in.Generation) || job == nil || job.Kind != biz.ConfigBuildTask {
		return 0, biz.ConfigError("INVALID_REQUEST")
	}
	err = r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		task, e := taskRowLock(r.System.CustomerRepo, ctx, tx, job.ID)
		if e != nil {
			return e
		}
		if task.Status != outbox.StatusRUNNING || task.Revision != job.Revision || task.LeaseUntil == nil || !r.Store.Now().Before(*task.LeaseUntil) {
			return biz.CustomerError("TASK_LEASE_LOST")
		}
		meta, e := tx.SystemTask.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		if meta.CancelRequestedAt != nil {
			return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
		}
		// Payload is authenticated/decrypted by the runner; also bind ownership before touching node state.
		if meta.ResourceType != "node" || meta.ResourceID != strconv.FormatUint(in.NodeID, 10) {
			return biz.ConfigError("INVALID_REQUEST")
		}
		n, e := r.buildNode(ctx, tx.Client(), in.NodeID)
		if e != nil {
			return e
		}
		s, e := configStateRow(ctx, tx.Client(), n.ID, false)
		if e != nil {
			return e
		}
		id = n.ID
		if in.Generation <= s.BuiltGeneration {
			return nil
		}
		if in.Generation > s.RequestedGeneration {
			return biz.ConfigError("INVALID_REQUEST")
		}
		if len(r.Signer) != ed25519.PrivateKeySize {
			return biz.ConfigError("SIGNING_UNCONFIGURED")
		}
		b, required, e := r.snapshot(ctx, tx, n, s)
		if e != nil {
			return e
		}
		agentQuery := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(n.ID), nodeagent.CredentialRevokedAtIsNil())
		if r.Store.driver == "postgres" {
			agentQuery.ForUpdate()
		} // Heartbeats cannot change schema/capabilities until publication commits.
		agent, e := agentQuery.Only(ctx)
		if ent.IsNotFound(e) {
			return biz.ConfigError("NOT_READY")
		}
		if e != nil {
			return e
		}
		if configbundle.CheckCapabilities(b.SchemaVersion, required, agent.Capabilities, agent.SupportedSchemaVersions) != nil {
			return biz.ConfigError("CAPABILITY_UNSUPPORTED")
		}
		raw, e := configbundle.Encode(b)
		if e != nil {
			return e
		}
		defer clear(raw)
		if e = ctx.Err(); e != nil {
			return e
		}
		if !r.Store.Now().Before(*task.LeaseUntil) {
			return biz.CustomerError("TASK_LEASE_LOST")
		}
		version := s.DesiredVersion + 1
		if version > 1<<63-1 {
			return biz.ConfigError("VERSION_EXHAUSTED")
		}
		sha := configbundle.SHA256(raw)
		sealed, e := r.System.secrets.Seal(biz.ConfigBlobAAD(sha), raw)
		if e != nil {
			return e
		}
		if e = tx.ConfigBlob.CreateBulk(tx.ConfigBlob.Create().SetID(sha).SetSize(int64(len(raw))).SetContentCiphertext(sealed)).OnConflictColumns(configblob.FieldID).DoNothing().Exec(ctx); e != nil {
			return e
		}
		m := configbundle.Metadata{NodeID: n.ID, Version: version, Schema: b.SchemaVersion, SHA256: sha, Size: int64(len(raw))}
		sig, e := configbundle.Sign(r.Signer, m)
		if e != nil {
			return e
		}
		if e = tx.NodeConfigVersion.Create().SetNodeID(n.ID).SetVersion(version).SetGeneration(in.Generation).SetBlobSha256(sha).SetSchemaVersion(b.SchemaVersion).SetSignature(sig).SetCreatedAt(r.Store.Now()).Exec(ctx); e != nil {
			return e
		}
		if e = tx.ConfigState.UpdateOneID(s.ID).SetDesiredVersion(version).SetBuiltGeneration(in.Generation).SetStatus(configstate.StatusPENDING).SetLastError("").Exec(ctx); e != nil {
			return e
		}
		s.DesiredVersion = version
		return r.cleanVersions(ctx, tx, s)
	})
	if err != nil {
		code := "BUILD_FAILED"
		if errors.Is(err, context.Canceled) || biz.IsLicenseReadOnly(err) {
			return 0, err
		}
		for _, c := range []string{"SIGNING_UNCONFIGURED", "CAPABILITY_UNSUPPORTED", "NOT_READY"} {
			if kerrors.Reason(err) == "CONFIG_"+c {
				code = c
			}
		}
		// Only current build failures alter the projection; a late worker must never erase newer state.
		persistErr := r.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			task, e := taskRowLock(r.System.CustomerRepo, ctx, tx, job.ID)
			if e != nil {
				return e
			}
			if task.Status != outbox.StatusRUNNING || task.Revision != job.Revision || task.LeaseUntil == nil || !r.Store.Now().Before(*task.LeaseUntil) {
				return nil
			}
			meta, e := tx.SystemTask.Get(ctx, job.ID)
			if e != nil {
				return e
			}
			if meta.CancelRequestedAt != nil {
				return nil
			}
			_, e = tx.ConfigState.Update().Where(configstate.NodeIDEQ(in.NodeID), configstate.RequestedGenerationEQ(in.Generation), configstate.BuiltGenerationLT(in.Generation)).SetStatus(configstate.StatusFAILED).SetLastError(code).Save(ctx)
			return e
		})
		return 0, errors.Join(err, persistErr)
	}
	return id, nil
}
func (r *NodeConfigRepo) cleanVersions(ctx context.Context, tx *ent.Tx, s *ent.ConfigState) error {
	rows, e := tx.NodeConfigVersion.Query().Where(nodeconfigversion.NodeIDEQ(s.NodeID)).All(ctx)
	if e != nil {
		return e
	}
	versions := []uint64{}
	pins := []uint64{s.DesiredVersion, s.AppliedVersion}
	var latestConfirmed uint64
	for _, v := range rows {
		versions = append(versions, v.Version)
		if v.Status == nodeconfigversion.StatusSYNCED {
			latestConfirmed = max(latestConfirmed, v.Version)
		}
		if v.Status == nodeconfigversion.StatusAPPLYING {
			pins = append(pins, v.Version, v.RollbackVersion)
		}
	}
	pins = append(pins, latestConfirmed) // Protect an old APPLIED report even before its next heartbeat; it must not change the desired-state projection.
	a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(s.NodeID)).Only(ctx)
	if e == nil {
		pins = append(pins, a.ReportedAppliedVersion)
	} else if !ent.IsNotFound(e) {
		return e
	}
	keep := biz.RetainedConfigVersions(versions, 20, pins...)
	candidates := map[string]bool{}
	for _, v := range rows {
		if !keep[v.Version] {
			if e = tx.NodeConfigVersion.DeleteOneID(v.ID).Exec(ctx); e != nil {
				return e
			}
			candidates[v.BlobSha256] = true
		}
	}
	// The inventory fence serializes publication, result processing and GC across nodes; shared blobs cannot race a new reference.
	for sha := range candidates {
		used, e := tx.NodeConfigVersion.Query().Where(nodeconfigversion.BlobSha256EQ(sha)).Exist(ctx)
		if e != nil {
			return e
		}
		if !used {
			if e = tx.ConfigBlob.DeleteOneID(sha).Exec(ctx); e != nil {
				return e
			}
		}
	}
	return nil
}
func (r *NodeConfigRepo) ingest(ctx context.Context, run func(context.Context, *ent.Tx) error) error {
	ctx = biz.WithAgentIngest(ctx)
	return r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.Store.driver == "postgres" {
			if _, e := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); e != nil {
				return e
			}
		}
		return run(ctx, tx)
	})
}
func (r *NodeConfigRepo) version(ctx context.Context, c *ent.Client, id, v uint64) (*ent.NodeConfigVersion, error) {
	row, e := c.NodeConfigVersion.Query().Where(nodeconfigversion.NodeIDEQ(id), nodeconfigversion.VersionEQ(v)).Only(ctx)
	if ent.IsNotFound(e) {
		return nil, biz.AgentError("NOT_FOUND")
	}
	return row, e
}
func (r *NodeConfigRepo) Download(ctx context.Context, id, v uint64) (result *biz.ConfigDownload, err error) {
	err = r.ingest(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.buildNode(ctx, tx.Client(), id); e != nil {
			return biz.AgentError("NOT_FOUND")
		}
		active, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id), nodeagent.CredentialRevokedAtIsNil()).Exist(ctx)
		if e != nil {
			return e
		}
		if !active {
			return biz.AgentError("AUTHENTICATION_FAILED")
		}
		row, e := r.version(ctx, tx.Client(), id, v)
		if e != nil {
			return e
		}
		blob, e := tx.ConfigBlob.Get(ctx, row.BlobSha256)
		if e != nil {
			return e
		}
		raw, e := r.System.secrets.Open(biz.ConfigBlobAAD(blob.ID), blob.ContentCiphertext)
		if e != nil {
			return e
		}
		m := configbundle.Metadata{NodeID: id, Version: v, Schema: row.SchemaVersion, SHA256: blob.ID, Size: blob.Size, Signature: row.Signature}
		if int64(len(raw)) != blob.Size || configbundle.SHA256(raw) != blob.ID {
			clear(raw)
			return biz.ConfigError("INVALID_BLOB")
		}
		s, e := configStateRow(ctx, tx.Client(), id, false)
		if e != nil {
			clear(raw)
			return e
		}
		if row.ResultHash == "" {
			if e = tx.NodeConfigVersion.UpdateOneID(row.ID).SetStatus(nodeconfigversion.StatusAPPLYING).SetRollbackVersion(s.AppliedVersion).Exec(ctx); e != nil {
				clear(raw)
				return e
			}
			if v == s.DesiredVersion && s.BuiltGeneration == s.RequestedGeneration {
				if e = tx.ConfigState.UpdateOneID(s.ID).SetStatus(configstate.StatusAPPLYING).Exec(ctx); e != nil {
					clear(raw)
					return e
				}
			}
		}
		result = &biz.ConfigDownload{Metadata: m, Content: raw}
		return nil
	})
	if err != nil && result != nil {
		clear(result.Content)
		result = nil
	}
	return result, err
}
func (r *NodeConfigRepo) Result(ctx context.Context, id uint64, req *agentpb.ConfigResultRequest) error {
	if e := biz.ValidateConfigResult(req); e != nil {
		return e
	}
	raw, e := json.Marshal(req)
	if e != nil {
		return e
	}
	defer clear(raw)
	hash := configbundle.SHA256(raw)
	return r.ingest(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := nodeRow(ctx, tx.Client(), id); e != nil {
			return biz.AgentError("NOT_FOUND")
		}
		active, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id), nodeagent.CredentialRevokedAtIsNil()).Exist(ctx)
		if e != nil {
			return e
		}
		if !active {
			return biz.AgentError("AUTHENTICATION_FAILED")
		}
		v, e := r.version(ctx, tx.Client(), id, req.Version)
		if e != nil {
			return e
		}
		if v.ResultHash != "" {
			if v.ResultHash == hash {
				return nil
			}
			return biz.ConfigError("RESULT_CONFLICT")
		}
		if v.Status != nodeconfigversion.StatusAPPLYING {
			return biz.ConfigError("NOT_READY")
		}
		if req.RollbackVersion != 0 {
			rollback, e := r.version(ctx, tx.Client(), id, req.RollbackVersion)
			if e != nil || rollback.Status != nodeconfigversion.StatusSYNCED {
				return biz.AgentError("INVALID_REQUEST")
			}
		}
		sealed, e := r.System.secrets.Seal(biz.ConfigResultAAD(id, req.Version), raw)
		if e != nil {
			return e
		}
		status := nodeconfigversion.StatusFAILED
		if req.Status == "APPLIED" {
			status = nodeconfigversion.StatusSYNCED
		}
		if e = tx.NodeConfigVersion.UpdateOneID(v.ID).SetStatus(status).SetRollbackVersion(req.RollbackVersion).SetErrorCode(req.ErrorCode).SetResultHash(hash).SetResultCiphertext(sealed).Exec(ctx); e != nil {
			return e
		}
		s, e := configStateRow(ctx, tx.Client(), id, false)
		if e != nil {
			return e
		}
		// R-CFG-03: old reports change history only, including the old report's status and diagnostics.
		if req.Version != s.DesiredVersion {
			return nil
		}
		update := tx.ConfigState.UpdateOneID(s.ID).SetStatus(configstate.Status(status)).SetLastError(req.ErrorCode)
		if req.Status == "APPLIED" {
			update.SetAppliedVersion(req.Version)
			if s.RequestedGeneration > s.BuiltGeneration {
				update.SetStatus(configstate.StatusPENDING)
			}
		} else {
			update.SetAppliedVersion(req.RollbackVersion)
		}
		return update.Exec(ctx)
	})
}
