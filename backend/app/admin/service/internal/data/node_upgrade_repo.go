package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	agent "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/upgradebatch"
	"cdn-go/app/admin/service/internal/data/ent/upgradetarget"
	"cdn-go/pkg/agentupgrade"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"cdn-go/pkg/nodeartifacts"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/google/uuid"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type NodeUpgradeRepo struct {
	Nodes            *NodeRepo
	System           *SystemRepo
	Catalog          *nodeartifacts.Catalog
	InitialArtifacts interface {
		OpenArtifact(context.Context, uint64, string, string) (*nodeartifacts.Download, error)
	}
}

func NewNodeUpgradeRepo(n *NodeRepo, s *SystemRepo, c *nodeartifacts.Catalog) *NodeUpgradeRepo {
	return &NodeUpgradeRepo{Nodes: n, System: s, Catalog: c}
}
func upgradeTime(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}
func (r *NodeUpgradeRepo) dto(ctx context.Context, c *ent.Client, b *ent.UpgradeBatch) (*pb.NodeUpgrade, error) {
	ts, e := c.UpgradeTarget.Query().Where(upgradetarget.BatchIDEQ(b.ID)).Order(upgradetarget.ByPosition()).All(ctx)
	if e != nil {
		return nil, e
	}
	d := &pb.NodeUpgrade{Id: b.ID, Version: b.Version, MinimumVersion: b.MinimumVersion, Status: b.Status, LastError: b.LastError, BatchSize: uint32(b.BatchSize), TaskId: b.TaskID, CanaryHealthyAt: upgradeTime(b.CanaryHealthyAt), CompletedAt: upgradeTime(b.CompletedAt), CreatedAt: timestamppb.New(b.CreatedAt)}
	for _, t := range ts {
		d.Targets = append(d.Targets, &pb.NodeUpgradeTarget{Id: t.ID, NodeId: t.NodeID, BatchNumber: uint32(t.BatchNumber), SourceVersion: t.SourceVersion, Status: t.Status, LastError: t.LastError, RollbackVersion: t.RollbackVersion, StartedAt: upgradeTime(t.StartedAt), HealthyAt: upgradeTime(t.HealthyAt)})
	}
	return d, nil
}
func (r *NodeUpgradeRepo) Get(ctx context.Context, id uint64) (*pb.NodeUpgrade, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	b, e := r.Nodes.client.UpgradeBatch.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, biz.UpgradeError("NOT_FOUND")
	}
	if e != nil {
		return nil, e
	}
	return r.dto(ctx, r.Nodes.client, b)
}
func (r *NodeUpgradeRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListNodeUpgradesResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: []string{"id", "node_id", "version", "status"}, SortFields: []string{"id", "created_at"}, UnsignedFields: map[string]int{"id": 64, "node_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	e = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		if c.Field != "node_id" {
			return nil
		}
		if c.Op != paging.Operator_EQ {
			return biz.UpgradeError("INVALID_REQUEST")
		}
		id, e := strconv.ParseUint(c.GetValue(), 10, 63)
		if e != nil || id == 0 {
			return biz.UpgradeError("INVALID_REQUEST")
		}
		targets, e := r.Nodes.client.UpgradeTarget.Query().Where(upgradetarget.NodeIDEQ(id)).All(ctx)
		if e != nil {
			return e
		}
		ids := make([]uint64, 0, len(targets))
		for _, t := range targets {
			ids = append(ids, t.BatchID)
		}
		nodeIDSetCondition(c, "id", ids)
		return nil
	})
	if e != nil {
		return nil, e
	}
	m := mapper.NewCopierMapper[pb.NodeUpgrade, ent.UpgradeBatch]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(copierutil.NewTimeStringConverterPair())
	repo := crud.NewRepository[ent.UpgradeBatchQuery, ent.UpgradeBatchSelect, ent.UpgradeBatchCreate, ent.UpgradeBatchCreateBulk, ent.UpgradeBatchUpdate, ent.UpgradeBatchUpdateOne, ent.UpgradeBatchDelete, predicate.UpgradeBatch, pb.NodeUpgrade, ent.UpgradeBatch](m)
	q := r.Nodes.client.UpgradeBatch.Query()
	rows, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	result := &pb.ListNodeUpgradesResponse{Items: []*pb.NodeUpgrade{}, Total: rows.Total}
	for _, row := range rows.Items {
		b, e := r.Nodes.client.UpgradeBatch.Get(ctx, row.Id)
		if e != nil {
			return nil, e
		}
		d, e := r.dto(ctx, r.Nodes.client, b)
		if e != nil {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}
func (r *NodeUpgradeRepo) Create(ctx context.Context, req *pb.CreateNodeUpgradeRequest) (result *pb.NodeUpgrade, err error) {
	if req == nil || len(req.NodeIds) == 0 || len(req.NodeIds) > 10000 {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	u, e := uuid.Parse(req.RequestId)
	if e != nil || u == uuid.Nil || u.String() != req.RequestId {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	seen := map[uint64]bool{}
	for _, id := range req.NodeIds {
		if !biz.ValidNodeID(id) || seen[id] {
			return nil, biz.UpgradeError("INVALID_REQUEST")
		}
		seen[id] = true
	}
	if r.Catalog == nil {
		return nil, biz.UpgradeError("NOT_READY")
	}
	release, e := r.Catalog.Get(req.Version)
	if e != nil {
		return nil, e
	}
	var file nodeartifacts.Artifact
	for _, f := range release.Files {
		if f.Component == "agent" {
			file = f
		}
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		prior, e := tx.UpgradeBatch.Query().Where(upgradebatch.RequestIDEQ(req.RequestId)).Only(ctx)
		if e == nil {
			d, e := r.dto(ctx, tx.Client(), prior)
			if e != nil {
				return e
			}
			ids := []uint64{}
			for _, t := range d.Targets {
				ids = append(ids, t.NodeId)
			}
			if prior.Version != req.Version || !slices.Equal(ids, req.NodeIds) {
				return biz.UpgradeError("REQUEST_CONFLICT")
			}
			result = d
			return nil
		}
		if !ent.IsNotFound(e) {
			return e
		}
		sources := make([]string, len(req.NodeIds))
		for i, id := range req.NodeIds {
			n, e := editableNode(ctx, tx.Client(), id)
			if e != nil {
				return e
			}
			enabled, e := nodeAllowsTasks(ctx, tx.Client(), id)
			if e != nil {
				return e
			}
			if n.Status != node.StatusENABLED || !enabled {
				return biz.UpgradeError("NODE_UNAVAILABLE")
			}
			a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id), nodeagent.CredentialRevokedAtIsNil()).Only(ctx)
			if e != nil {
				return e
			}
			if !biz.UpgradeOnline(a.LastHeartbeatAt, r.Nodes.Now()) {
				return biz.UpgradeError("OFFLINE")
			}
			if agentupgrade.Eligible(a.AgentVersion, release.Version, release.MinimumUpgradeVersion) != nil {
				return biz.UpgradeError("VERSION_REJECTED")
			}
			busy, e := tx.UpgradeTarget.Query().Where(upgradetarget.NodeIDEQ(id), upgradetarget.StatusNotIn("SUCCEEDED", "FAILED", "CANCELLED", "ROLLED_BACK")).Exist(ctx)
			if e != nil {
				return e
			}
			if busy {
				return biz.UpgradeError("BUSY")
			}
			sources[i] = a.AgentVersion
		}
		b, e := tx.UpgradeBatch.Create().SetRequestID(req.RequestId).SetVersion(release.Version).SetMinimumVersion(release.MinimumUpgradeVersion).SetManifestSha256(release.ManifestSHA256).SetAgentName(file.Name).SetAgentSha256(file.SHA256).SetAgentSize(file.Size).SetTargetCount(len(req.NodeIds)).SetBatchSize(agentupgrade.BatchSize(len(req.NodeIds))).Save(ctx)
		if e != nil {
			return e
		}
		for i, id := range req.NodeIds {
			number := 0
			if i > 0 {
				number = 1 + (i-1)/b.BatchSize
			}
			if e = tx.UpgradeTarget.Create().SetBatchID(b.ID).SetNodeID(id).SetPosition(i).SetBatchNumber(number).SetSourceVersion(sources[i]).Exec(ctx); e != nil {
				return e
			}
		}
		raw, e := json.Marshal(struct {
			BatchID uint64 `json:"batch_id"`
		}{b.ID})
		if e != nil {
			return e
		}
		key := fmt.Sprintf("node-upgrade:%d", b.ID)
		sealed, e := r.System.secrets.Seal("master:system-outbox:"+key, raw)
		if e != nil {
			return e
		}
		job, e := tx.Outbox.Create().SetType(biz.NodeUpgradeTask).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
		if e != nil {
			return e
		}
		if e = RecordSystemTaskTx(ctx, tx, job, biz.TaskOptions{Name: "Agent 分批升级", ResourceType: "node_upgrade", ResourceID: strconv.FormatUint(b.ID, 10), FailureAlert: true}); e != nil {
			return e
		}
		b, e = tx.UpgradeBatch.UpdateOne(b).SetTaskID(job.ID).Save(ctx)
		if e != nil {
			return e
		}
		result, e = r.dto(ctx, tx.Client(), b)
		return e
	})
	return result, err
}
func (r *NodeUpgradeRepo) dispatch(ctx context.Context, tx *ent.Tx, b *ent.UpgradeBatch, t *ent.UpgradeTarget) error {
	a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(t.NodeID)).Only(ctx)
	if e != nil {
		return e
	}
	if a.AgentVersion != t.SourceVersion || agentupgrade.Eligible(a.AgentVersion, b.Version, b.MinimumVersion) != nil {
		return biz.UpgradeError("VERSION_CHANGED")
	}
	p := agentupgrade.Payload{BatchID: b.ID, TargetID: t.ID, Source: t.SourceVersion, Version: b.Version, Minimum: b.MinimumVersion, ManifestSHA256: b.ManifestSha256, Name: b.AgentName, SHA256: b.AgentSha256, Size: b.AgentSize}
	if e = p.Validate(); e != nil {
		return e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return e
	}
	key := fmt.Sprintf("node-upgrade-target:%d", t.ID)
	sealed, e := r.System.secrets.Seal("master:system-outbox:"+key, raw)
	if e != nil {
		return e
	}
	row, e := tx.Outbox.Create().SetType(biz.NodeTaskOutboxType).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
	if e != nil {
		return e
	}
	if e = RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{Name: "Agent 升级目标", ResourceType: "node", ResourceID: strconv.FormatUint(t.NodeID, 10)}); e != nil {
		return e
	}
	if e = tx.NodeTask.Create().SetID(row.ID).SetOutboxID(row.ID).SetNodeID(t.NodeID).SetType("UPGRADE_AGENT").Exec(ctx); e != nil {
		return e
	}
	return tx.UpgradeTarget.UpdateOne(t).SetTaskID(row.ID).SetStatus("QUEUED").Exec(ctx)
}
func upgradeTargetTerminal(s string) bool {
	return slices.Contains([]string{"SUCCEEDED", "FAILED", "ROLLED_BACK", "CANCELLED"}, s)
}
func upgradeBatchTerminal(s string) bool {
	return slices.Contains([]string{"SUCCEEDED", "FAILED", "CANCELLED"}, s)
}
func (r *NodeUpgradeRepo) cancelLaunch(ctx context.Context, tx *ent.Tx, t *ent.UpgradeTarget) error {
	if t.TaskID == 0 {
		return nil
	}
	row, e := taskRowLock(r.System.CustomerRepo, ctx, tx, t.TaskID)
	if e != nil {
		return e
	}
	if biz.TaskTerminal(string(row.Status)) {
		return nil
	}
	if e = tx.SystemTask.UpdateOneID(row.ID).SetCancelRequestedAt(r.Nodes.Now()).Exec(ctx); e != nil {
		return e
	}
	if row.Status != outbox.StatusRUNNING {
		return finishTaskState(ctx, tx, row, r.Nodes.Now(), "CANCELLED", "UPGRADE_STOPPED")
	}
	return nil
}

// Execute advances one fenced checkpoint; five-minute waits never hold an SQL transaction or a worker attempt.
func (r *NodeUpgradeRepo) Execute(ctx context.Context, job *biz.TaskJob) error {
	if job == nil || job.Kind != biz.NodeUpgradeTask {
		return biz.UpgradeError("INVALID_REQUEST")
	}
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var p struct {
		BatchID uint64 `json:"batch_id"`
	}
	if json.Unmarshal(raw, &p) != nil || p.BatchID == 0 {
		return biz.UpgradeError("INVALID_REQUEST")
	}
	var state string
	var stopReason string
	e = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := taskRowLock(r.System.CustomerRepo, ctx, tx, job.ID)
		if e != nil {
			return e
		}
		if row.Status != outbox.StatusRUNNING || row.Revision != job.Revision || row.LeaseUntil == nil || !r.Nodes.Now().Before(*row.LeaseUntil) {
			return biz.CustomerError("TASK_LEASE_LOST")
		}
		b, e := tx.UpgradeBatch.Get(ctx, p.BatchID)
		if e != nil {
			return e
		}
		if b.TaskID != job.ID {
			return biz.UpgradeError("INVALID_REQUEST")
		}
		meta, e := tx.SystemTask.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		state, e = r.step(ctx, tx, b, meta.CancelRequestedAt != nil)
		if e != nil {
			return e
		}
		fresh, e := tx.UpgradeBatch.Get(ctx, b.ID)
		if e != nil {
			return e
		}
		stopReason = fresh.LastError
		return nil
	})
	if e != nil {
		return e
	}
	if state == "CANCELLED" || stopReason == "TASK_CANCELLED" {
		return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
	}
	if state == "FAILED" || stopReason != "" {
		return &biz.UpgradeFailed{}
	}
	if state == "SUCCEEDED" {
		return nil
	}
	return &biz.TaskDeferred{Reason: "NODE_UPGRADE_WAIT", Delay: time.Second}
}
func (r *NodeUpgradeRepo) step(ctx context.Context, tx *ent.Tx, b *ent.UpgradeBatch, cancel bool) (string, error) {
	if upgradeBatchTerminal(b.Status) {
		return b.Status, nil
	}
	ts, e := tx.UpgradeTarget.Query().Where(upgradetarget.BatchIDEQ(b.ID)).Order(upgradetarget.ByPosition()).All(ctx)
	if e != nil {
		return "", e
	}
	now := r.Nodes.Now()
	reason := b.LastError
	if cancel {
		reason = "TASK_CANCELLED"
	}
	for _, t := range ts {
		if upgradeTargetTerminal(t.Status) {
			continue
		}
		a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(t.NodeID)).Only(ctx)
		if e != nil {
			return "", e
		}
		n, e := tx.Node.Get(ctx, t.NodeID)
		if e != nil {
			return "", e
		}
		failure := ""
		if !biz.UpgradeOnline(a.LastHeartbeatAt, now) {
			failure = "NODE_OFFLINE"
		}
		enabled, e := nodeAllowsTasks(ctx, tx.Client(), t.NodeID)
		if e != nil && n.DeletedAt == nil {
			return "", e
		}
		if n.Status != node.StatusENABLED || !enabled || n.DeletedAt != nil || a.CredentialRevokedAt != nil {
			failure = "NODE_UNAVAILABLE"
		}
		if t.StartedAt != nil && t.HealthyAt == nil && !now.Before(t.StartedAt.Add(agentupgrade.HealthTimeout)) {
			failure = "HEALTH_TIMEOUT"
		}
		if t.HealthyAt != nil && a.AgentVersion != b.Version {
			failure = "HEALTH_VERSION_CHANGED"
		}
		if t.Status == "QUEUED" && a.AgentVersion != t.SourceVersion {
			failure = "VERSION_CHANGED"
		}
		if t.TaskID != 0 && t.Status != "ROLLBACK_PENDING" {
			j, e := tx.Outbox.Get(ctx, t.TaskID)
			if e != nil {
				return "", e
			}
			m, e := tx.SystemTask.Get(ctx, t.TaskID)
			if e != nil {
				return "", e
			}
			if (biz.TaskTerminal(string(j.Status)) && j.Status != outbox.StatusSUCCEEDED) || m.CancelRequestedAt != nil {
				failure = "TARGET_TASK_CANCELLED"
			}
			if j.Status == outbox.StatusSUCCEEDED && t.HealthyAt == nil {
				failure = "UPGRADE_UNCONFIRMED"
			}
			if t.Status == "QUEUED" && j.Status == outbox.StatusRUNNING && (j.LeaseUntil == nil || !now.Before(*j.LeaseUntil)) {
				failure = "DISPATCH_LEASE_LOST"
			}
			if t.TaskRevision != 0 && (j.Revision != t.TaskRevision || j.LeaseUntil == nil || !now.Before(*j.LeaseUntil)) {
				failure = "TARGET_LEASE_LOST"
			}
		}
		if failure != "" && t.Status != "ROLLBACK_PENDING" {
			if reason == "" {
				reason = failure
			}
			status := "FAILED"
			if t.StartedAt != nil {
				status = "ROLLBACK_PENDING"
			}
			if e = tx.UpgradeTarget.UpdateOne(t).SetStatus(status).SetLastError(failure).Exec(ctx); e != nil {
				return "", e
			}
			t.Status = status
			t.LastError = failure
			if t.StartedAt == nil {
				if e = r.cancelLaunch(ctx, tx, t); e != nil {
					return "", e
				}
			}
		}
	}
	if reason != "" {
		active := false
		for _, t := range ts {
			if t.StartedAt == nil && !upgradeTargetTerminal(t.Status) {
				if e = r.cancelLaunch(ctx, tx, t); e != nil {
					return "", e
				}
				if e = tx.UpgradeTarget.UpdateOne(t).SetStatus("CANCELLED").SetLastError("UPGRADE_STOPPED").Exec(ctx); e != nil {
					return "", e
				}
				t.Status = "CANCELLED"
			}
			if !upgradeTargetTerminal(t.Status) && t.Status != "HEALTHY" {
				active = true
			}
		}
		state := "STOPPING"
		if !active {
			state = "FAILED"
			if reason == "TASK_CANCELLED" {
				state = "CANCELLED"
			}
		}
		u := tx.UpgradeBatch.UpdateOne(b).SetStatus(state).SetLastError(reason)
		if upgradeBatchTerminal(state) {
			u.SetCompletedAt(now)
		}
		return state, u.Exec(ctx)
	}
	if ts[0].HealthyAt != nil {
		b.CanaryHealthyAt = ts[0].HealthyAt
		if now.Before(ts[0].HealthyAt.Add(agentupgrade.Observation)) {
			return "OBSERVING", tx.UpgradeBatch.UpdateOne(b).SetStatus("OBSERVING").SetCanaryHealthyAt(*ts[0].HealthyAt).Exec(ctx)
		}
	}
	allHealthy := true
	next := -1
	for _, t := range ts {
		if t.Status != "HEALTHY" && t.Status != "SUCCEEDED" {
			allHealthy = false
			if next < 0 {
				next = t.BatchNumber
			}
		}
	}
	if allHealthy {
		return "SUCCEEDED", tx.UpgradeBatch.UpdateOne(b).SetStatus("SUCCEEDED").SetCompletedAt(now).Exec(ctx)
	}
	for _, t := range ts {
		if t.BatchNumber == next && t.Status != "PENDING" {
			return "UPGRADING", nil
		}
	}
	for _, t := range ts {
		if t.BatchNumber == next && t.Status == "PENDING" {
			if e = r.dispatch(ctx, tx, b, t); e != nil {
				if errors.Is(e, agentupgrade.ErrVersion) || kerrors.Reason(e) == "NODE_UPGRADE_VERSION_CHANGED" {
					return "STOPPING", tx.UpgradeBatch.UpdateOne(b).SetStatus("STOPPING").SetLastError("VERSION_CHANGED").Exec(ctx)
				}
				return "", e
			}
		}
	}
	return "UPGRADING", tx.UpgradeBatch.UpdateOne(b).SetStatus("UPGRADING").Exec(ctx)
}

// Reconcile only converges an already cancelled/failed controller task; it cannot grant a fresh execution window.
func (r *NodeUpgradeRepo) Reconcile(ctx context.Context) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		bs, e := tx.UpgradeBatch.Query().Where(upgradebatch.StatusNotIn("SUCCEEDED", "FAILED", "CANCELLED")).All(ctx)
		if e != nil {
			return e
		}
		for _, b := range bs {
			j, e := tx.Outbox.Get(ctx, b.TaskID)
			if e != nil {
				return e
			}
			if !biz.TaskTerminal(string(j.Status)) {
				continue
			}
			if j.Status != outbox.StatusCANCELLED && b.LastError == "" {
				if e = tx.UpgradeBatch.UpdateOne(b).SetLastError("CONTROLLER_TASK_FAILED").Exec(ctx); e != nil {
					return e
				}
				b.LastError = "CONTROLLER_TASK_FAILED"
			}
			if _, e = r.step(ctx, tx, b, j.Status == outbox.StatusCANCELLED); e != nil {
				return e
			}
		}
		return nil
	})
}

// Report renews only the owning NodeTask lease, and keeps domain health distinct from queue delivery.
func (r *NodeUpgradeRepo) Report(ctx context.Context, nodeID uint64, q *agent.UpgradeStatusRequest) (response *agent.UpgradeStatusResponse, err error) {
	if q == nil || !biz.ValidNodeID(q.TargetId) || !biz.ValidNodeID(q.TaskId) || q.LeaseRevision == 0 || len(q.Version) > 128 || !slices.Contains([]string{"STARTED", "HEALTHY", "FAILED", "ROLLED_BACK", "STOPPED"}, q.Stage) || len(q.ErrorCode) > 80 {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		t, e := tx.UpgradeTarget.Get(ctx, q.TargetId)
		if ent.IsNotFound(e) {
			return biz.UpgradeError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if t.NodeID != nodeID || t.TaskID != q.TaskId {
			return biz.UpgradeError("NOT_FOUND")
		}
		b, e := tx.UpgradeBatch.Get(ctx, t.BatchID)
		if e != nil {
			return e
		}
		row, e := taskRowLock(r.System.CustomerRepo, ctx, tx, t.TaskID)
		if e != nil {
			return e
		}
		metadata, e := tx.NodeTask.Get(ctx, t.TaskID)
		if e != nil {
			return e
		}
		if row.Type != biz.NodeTaskOutboxType || metadata.NodeID != nodeID || metadata.Type != "UPGRADE_AGENT" {
			return biz.UpgradeError("NOT_FOUND")
		}
		response = &agent.UpgradeStatusResponse{Action: "WAIT"}
		now := r.Nodes.Now()
		if t.StartedAt != nil {
			response.ExecutionDeadline = timestamppb.New(t.StartedAt.Add(agentupgrade.HealthTimeout))
		}
		if q.Stage == "ROLLED_BACK" && t.TaskRevision == q.LeaseRevision && q.Version == t.SourceVersion && (t.Status == "ROLLBACK_PENDING" || t.Status == "ROLLED_BACK") {
			if e = tx.UpgradeTarget.UpdateOne(t).SetStatus("ROLLED_BACK").SetRollbackVersion(q.Version).SetReportedAt(now).Exec(ctx); e != nil {
				return e
			}
			// Also when the task was handed out again meanwhile, under another lease.
			if !biz.TaskTerminal(string(row.Status)) {
				if e = finishTaskState(ctx, tx, row, now, "FAILED", "UPGRADE_ROLLED_BACK"); e != nil {
					return e
				}
			}
			response.Action = "COMPLETE"
			return nil
		}
		if t.Status == "SUCCEEDED" && t.TaskRevision == q.LeaseRevision {
			response.Action = "COMPLETE"
			return nil
		}
		if upgradeTargetTerminal(t.Status) {
			// The target is settled. Whatever lease this attempt holds, its task has to end:
			// left open it is handed to the node again, ahead of every later one. / R-NODE-07
			response.Action = "CANCEL"
			if q.Stage == "ROLLED_BACK" {
				response.Action = "COMPLETE"
			}
			if biz.TaskTerminal(string(row.Status)) {
				return nil
			}
			return finishTaskState(ctx, tx, row, now, "CANCELLED", "UPGRADE_STOPPED")
		}
		if row.Status != outbox.StatusRUNNING || row.Revision != q.LeaseRevision || row.LeaseUntil == nil || !now.Before(*row.LeaseUntil) || t.TaskRevision != 0 && t.TaskRevision != q.LeaseRevision {
			return biz.UpgradeError("LEASE_LOST")
		}
		meta, e := tx.SystemTask.Get(ctx, row.ID)
		if e != nil {
			return e
		}
		main, e := tx.SystemTask.Get(ctx, b.TaskID)
		if e != nil {
			return e
		}
		mainRow, e := tx.Outbox.Get(ctx, b.TaskID)
		if e != nil {
			return e
		}
		cancel := meta.CancelRequestedAt != nil || main.CancelRequestedAt != nil || mainRow.Status == outbox.StatusCANCELLED
		if t.StartedAt == nil {
			if q.Stage != "STARTED" {
				return biz.UpgradeError("INVALID_STAGE")
			}
			enabled, e := nodeAllowsTasks(ctx, tx.Client(), nodeID)
			if e != nil {
				return e
			}
			if !enabled {
				response.Action = "CANCEL"
				return nil
			}
			if cancel || b.LastError != "" || upgradeBatchTerminal(b.Status) {
				response.Action = "CANCEL"
				return nil
			}
			a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(nodeID)).Only(ctx)
			if e != nil {
				return e
			}
			if q.Version != t.SourceVersion || a.AgentVersion != t.SourceVersion || agentupgrade.Eligible(q.Version, b.Version, b.MinimumVersion) != nil {
				return biz.UpgradeError("VERSION_CHANGED")
			}
			if !biz.UpgradeOnline(a.LastHeartbeatAt, now) {
				return biz.UpgradeError("OFFLINE")
			}
			if e = tx.UpgradeTarget.UpdateOne(t).SetTaskRevision(q.LeaseRevision).SetStartedAt(now).SetStatus("RUNNING").Exec(ctx); e != nil {
				return e
			}
			t.TaskRevision = q.LeaseRevision
			t.StartedAt = &now
			t.Status = "RUNNING"
			response.ExecutionDeadline = timestamppb.New(now.Add(agentupgrade.HealthTimeout))
		}
		if e = tx.Outbox.UpdateOne(row).SetLeaseUntil(now.Add(biz.TaskLease)).Exec(ctx); e != nil {
			return e
		}
		if t.Status == "ROLLBACK_PENDING" {
			response.Action = "ROLLBACK"
			return nil
		}
		if q.Stage == "FAILED" || q.Stage == "STOPPED" || cancel && t.HealthyAt == nil || t.HealthyAt == nil && !now.Before(t.StartedAt.Add(agentupgrade.HealthTimeout)) {
			reason := "LOCAL_HEALTH_FAILED"
			if cancel {
				reason = "TASK_CANCELLED"
			}
			if e = tx.UpgradeTarget.UpdateOne(t).SetStatus("ROLLBACK_PENDING").SetLastError(reason).SetReportedAt(now).Exec(ctx); e != nil {
				return e
			}
			if b.LastError == "" {
				if e = tx.UpgradeBatch.UpdateOne(b).SetLastError(reason).SetStatus("STOPPING").Exec(ctx); e != nil {
					return e
				}
			}
			response.Action = "ROLLBACK"
			return nil
		}
		if q.Stage == "HEALTHY" {
			if q.Version != b.Version || !q.LocalHealthy {
				return biz.UpgradeError("INVALID_HEALTH")
			}
			a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(nodeID)).Only(ctx)
			if e != nil {
				return e
			}
			if a.AgentVersion != b.Version || !biz.UpgradeOnline(a.LastHeartbeatAt, now) || a.LastHeartbeatAt.Before(*t.StartedAt) {
				return nil
			}
			if t.HealthyAt == nil {
				if e = tx.UpgradeTarget.UpdateOne(t).SetHealthyAt(now).SetStatus("HEALTHY").SetReportedAt(now).Exec(ctx); e != nil {
					return e
				}
				if e = rebuildAfterAgentChange(ctx, tx, nodeID, "AGENT_UPGRADED", now); e != nil {
					return e
				}
				t.HealthyAt = &now
			}
		}
		if t.HealthyAt != nil && (upgradeBatchTerminal(b.Status) || b.LastError != "" || cancel) {
			if e = tx.UpgradeTarget.UpdateOne(t).SetStatus("SUCCEEDED").SetReportedAt(now).Exec(ctx); e != nil {
				return e
			}
			if e = finishTaskState(ctx, tx, row, now, "SUCCEEDED", ""); e != nil {
				return e
			}
			response.Action = "COMPLETE"
		}
		return nil
	})
	return response, err
}

// Artifact grants only the bound Agent component for one active target; initial install bindings remain unchanged.
// rebuildAfterAgentChange gives the node a new configuration version. The edge scripts
// ship inside the agent but take effect only when a configuration is applied. / R-NODE-07
func rebuildAfterAgentChange(ctx context.Context, tx *ent.Tx, nodeID uint64, reason string, now time.Time) error {
	return RecordConfigChangeTx(ctx, tx, "node", nodeID, reason, []uint64{nodeID}, now)
}

func (r *NodeUpgradeRepo) Artifact(ctx context.Context, nodeID uint64, name string) (*nodeartifacts.Download, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	ts, e := r.Nodes.client.UpgradeTarget.Query().Where(upgradetarget.NodeIDEQ(nodeID), upgradetarget.StatusIn("QUEUED", "RUNNING")).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, t := range ts {
		b, e := r.Nodes.client.UpgradeBatch.Get(ctx, t.BatchID)
		if e != nil {
			return nil, e
		}
		if b.AgentName == name && b.LastError == "" && !upgradeBatchTerminal(b.Status) {
			return r.Catalog.Open(b.Version, name, b.ManifestSha256)
		}
	}
	return nil, biz.AgentError("NOT_FOUND")
}

func (r *NodeUpgradeRepo) OpenArtifact(ctx context.Context, id uint64, token, name string) (*nodeartifacts.Download, error) {
	if token == "" && id != 0 {
		file, e := r.Artifact(ctx, id, name)
		if e == nil {
			return file, nil
		}
		if kerrors.Reason(e) != "AGENT_NOT_FOUND" {
			return nil, e
		}
	}
	if r.InitialArtifacts == nil {
		return nil, biz.AgentError("NOT_FOUND")
	}
	return r.InitialArtifacts.OpenArtifact(ctx, id, token, name)
}
