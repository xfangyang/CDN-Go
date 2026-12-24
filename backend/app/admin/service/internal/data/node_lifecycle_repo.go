package data

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/nodetask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	appViewer "cdn-go/pkg/entgo/viewer"
	"entgo.io/ent/dialect/sql"
)

// NodeLifecycleKeys never returns key material through the portal action response.
type NodeLifecycleKeys interface {
	Ensure(context.Context, uint64, uint64) error
	Revoke(context.Context, uint64) error
}

// NodeLifecycleReferences is supplied by the real M4 DNS/membership/monitor domain.
// DB methods run under the common inventory fence. External methods MUST be
// idempotent by operation ID and confirm provider readback before returning nil.
// Capture includes active members and saved disable snapshots. No success-only adapter.
type NodeLifecycleReferences interface {
	Capture(context.Context, *ent.Client, *ent.Node, []*ent.NodeIP) ([]biz.NodeLifecycleMember, error)
	ValidateReplacement(context.Context, *ent.Client, *ent.Node, *ent.Node, []biz.NodeLifecycleMember, map[uint64]uint64) error
	RestoreMembers(context.Context, *ent.Client, uint64, []biz.NodeLifecycleMember) error
	TransferMembers(context.Context, *ent.Client, uint64, uint64, []biz.NodeLifecycleMember, map[uint64]uint64) error
	Withdraw(context.Context, uint64, *ent.Node, []*ent.NodeIP, []biz.NodeLifecycleMember) error
	RestoreDNS(context.Context, uint64, *ent.Node, []*ent.NodeIP, []biz.NodeLifecycleMember) error
	DeleteMonitorTargets(context.Context, *ent.Client, uint64) error
}

// NodeLifecycleDNSTransactions persists DNS intent before waiting for its worker.
// Returning false commits the intent while leaving the lifecycle stage unchanged.
type NodeLifecycleDNSTransactions interface {
	PrepareDNSTx(context.Context, *ent.Tx, *ent.NodeLifecycleOperation, bool) (bool, error)
}

type NodeLifecycleMemberValidator interface {
	ValidateRestore(context.Context, *ent.Client, uint64, []biz.NodeLifecycleMember) error
}

type NodeLifecycleFirewall interface{ Sync(context.Context) error }

type NodeLifecycleRepo struct {
	Nodes      *NodeRepo
	Configs    *NodeConfigRepo
	System     *SystemRepo
	Keys       NodeLifecycleKeys
	Firewall   NodeLifecycleFirewall
	References NodeLifecycleReferences
}

func NewNodeLifecycleRepo(nodes *NodeRepo, configs *NodeConfigRepo, system *SystemRepo, keys NodeLifecycleKeys) *NodeLifecycleRepo {
	return &NodeLifecycleRepo{Nodes: nodes, Configs: configs, System: system, Keys: keys}
}

type lifecyclePayload struct {
	OperationID uint64 `json:"operation_id"`
}

func (r *NodeLifecycleRepo) Get(ctx context.Context, nodeID uint64) (*ent.NodeLifecycleOperation, error) {
	if !biz.ValidNodeID(nodeID) {
		return nil, biz.LifecycleError("INVALID_REQUEST")
	}
	op, e := r.Nodes.client.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.Or(nodelifecycleoperation.NodeIDEQ(nodeID), nodelifecycleoperation.SourceNodeIDEQ(nodeID))).Order(nodelifecycleoperation.ByID(sql.OrderDesc())).First(appViewer.NewSystemViewerContext(ctx))
	if ent.IsNotFound(e) {
		return nil, nil
	}
	return op, e
}
func (r *NodeLifecycleRepo) capacity(ctx context.Context, c *ent.Client) error {
	if r.Nodes.License == nil {
		return nil
	}
	row, e := r.Nodes.License.row(ctx, c, true)
	if e != nil {
		return e
	}
	grant, mode, _ := r.Nodes.License.evaluate(row, r.Nodes.License.Now())
	if grant == nil || !mode.Writable() {
		return biz.LicenseDenied()
	}
	count, e := c.Node.Query().Where(node.DeletedAtIsNil()).Count(ctx)
	if e != nil {
		return e
	}
	if uint64(count) > uint64(grant.NodeLimit) {
		return biz.LifecycleError("NODE_LIMIT")
	}
	return nil
}
func (r *NodeLifecycleRepo) ips(ctx context.Context, c *ent.Client, id uint64) ([]*ent.NodeIP, error) {
	return c.NodeIP.Query().Where(nodeip.NodeIDEQ(id)).Order(nodeip.ByID()).All(ctx)
}

// M3 has no membership/DNS/monitor tables yet. Detect real table data before
// accepting a zero-reference path, so adding a future schema cannot silently
// bypass lifecycle integration. Unknown shapes fail closed until wired.
func checkLifecycleReferenceTables(ctx context.Context, c *ent.Client, driver string) error {
	query := "SELECT name FROM sqlite_master WHERE type='table'"
	if driver == "postgres" {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema()"
	}
	rows, e := c.QueryContext(ctx, query)
	if e != nil {
		return e
	}
	var tables []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			_ = rows.Close()
			return e
		}
		if strings.HasPrefix(name, "cdn_line_") || strings.HasPrefix(name, "cdn_dns_") || strings.HasPrefix(name, "cdn_monitor_") {
			tables = append(tables, name)
		}
	}
	e = rows.Err()
	_ = rows.Close()
	if e != nil {
		return e
	}
	for _, name := range tables {
		// Identifiers came from the database catalog; quote them rather than interpolate SQL text.
		countRows, err := c.QueryContext(ctx, "SELECT COUNT(*) FROM \""+strings.ReplaceAll(name, "\"", "\"\"")+"\"")
		if err != nil {
			return err
		}
		var count int64
		if countRows.Next() {
			err = countRows.Scan(&count)
		}
		if err == nil {
			err = countRows.Err()
		}
		_ = countRows.Close()
		if err != nil {
			return err
		}
		if count > 0 {
			return biz.LifecycleError("ADAPTER_UNAVAILABLE")
		}
	}
	return nil
}
func (r *NodeLifecycleRepo) capture(ctx context.Context, c *ent.Client, n *ent.Node) ([]biz.NodeLifecycleMember, error) {
	ips, e := r.ips(ctx, c, n.ID)
	if e != nil {
		return nil, e
	}
	if r.References != nil {
		return r.References.Capture(ctx, c, n, ips)
	}
	if e = checkLifecycleReferenceTables(ctx, c, r.Nodes.driver); e != nil {
		return nil, e
	}
	return []biz.NodeLifecycleMember{}, nil
}
func lifecycleIPs(rows []*ent.NodeIP) []biz.NodeLifecycleIP {
	ret := make([]biz.NodeLifecycleIP, 0, len(rows))
	for _, ip := range rows {
		ret = append(ret, biz.NodeLifecycleIP{ID: ip.ID, Address: ip.IP})
	}
	return ret
}
func (r *NodeLifecycleRepo) replacement(ctx context.Context, c *ent.Client, op *ent.NodeLifecycleOperation) (*ent.Node, *ent.Node, map[uint64]uint64, error) {
	old, e := nodeRow(ctx, c, op.SourceNodeID)
	if e != nil {
		return nil, nil, nil, e
	}
	target, e := nodeRow(ctx, c, op.NodeID)
	if e != nil {
		return nil, nil, nil, e
	}
	oldIPs, e := r.ips(ctx, c, old.ID)
	if e != nil {
		return nil, nil, nil, e
	}
	newIPs, e := r.ips(ctx, c, target.ID)
	if e != nil {
		return nil, nil, nil, e
	}
	mapping, e := biz.ReplacementIPMap(op.MemberSnapshot, lifecycleIPs(oldIPs), lifecycleIPs(newIPs), op.IPMappings)
	if e != nil {
		return nil, nil, nil, e
	}
	if r.References == nil {
		e = checkLifecycleReferenceTables(ctx, c, r.Nodes.driver)
	} else {
		e = r.References.ValidateReplacement(ctx, c, old, target, op.MemberSnapshot, mapping)
	}
	return old, target, mapping, e
}
func sameLifecycleRequest(op *ent.NodeLifecycleOperation, in biz.NodeLifecycleInput) bool {
	return op.NodeID == in.NodeID && string(op.Action) == string(in.Action) && op.RequestRevision == in.Revision && op.SourceNodeID == in.OldNodeID && op.SourceRevision == in.OldRevision && op.AreaID == in.AreaID && op.NodeType == in.Type && slices.Equal(op.IPMappings, in.IPMappings)
}
func (r *NodeLifecycleRepo) Start(ctx context.Context, in biz.NodeLifecycleInput) (result *ent.NodeLifecycleOperation, err error) {
	if e := biz.ValidateNodeLifecycleInput(in); e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := nodeRow(ctx, tx.Client(), in.NodeID)
		if e != nil {
			// A lost final deletion response can return the original completed operation;
			// this never revives inventory or requeues effects for a deleted node.
			prior, lookup := tx.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.NodeIDEQ(in.NodeID), nodelifecycleoperation.RequestRevisionEQ(in.Revision), nodelifecycleoperation.ActionEQ(nodelifecycleoperation.Action(in.Action)), nodelifecycleoperation.StatusEQ(nodelifecycleoperation.StatusDONE)).Order(nodelifecycleoperation.ByID(sql.OrderDesc())).First(ctx)
			if lookup == nil && sameLifecycleRequest(prior, in) {
				result = prior
				return nil
			}
			if lookup != nil && !ent.IsNotFound(lookup) {
				return errors.Join(e, lookup)
			}
			return e
		}
		if n.LifecycleOperationID != 0 {
			previous, e := tx.NodeLifecycleOperation.Get(ctx, n.LifecycleOperationID)
			if e != nil {
				return e
			}
			if sameLifecycleRequest(previous, in) {
				result = previous
				return r.requeue(ctx, tx, previous)
			}
			if previous.Status != nodelifecycleoperation.StatusDONE {
				return biz.LifecycleError("BUSY")
			}
		}
		if n.Revision != in.Revision {
			return biz.NodeError("CONFLICT_REVISION")
		}
		switch in.Action {
		case biz.NodeInitialize, biz.NodeReplace:
			if n.Status != node.StatusPENDING_INIT {
				return biz.LifecycleError("INVALID_STATE")
			}
		case biz.NodeEnable:
			if n.Status != node.StatusDISABLED {
				return biz.LifecycleError("INVALID_STATE")
			}
		case biz.NodeDisable:
			if n.Status != node.StatusENABLED {
				return biz.LifecycleError("INVALID_STATE")
			}
		case biz.NodeDelete:
			if n.Status == node.StatusDELETING {
				return biz.LifecycleError("INVALID_STATE")
			}
		}
		if in.Action == biz.NodeInitialize || in.Action == biz.NodeEnable || in.Action == biz.NodeReplace {
			if e = r.capacity(ctx, tx.Client()); e != nil {
				return e
			}
		}
		if in.Action == biz.NodeInitialize || in.Action == biz.NodeReplace {
			if e = requireNodeArea(ctx, tx.Client(), in.AreaID, true); e != nil {
				return e
			}
		}
		subject := n
		if in.Action == biz.NodeReplace {
			subject, e = editableNode(ctx, tx.Client(), in.OldNodeID)
			if e != nil {
				return e
			}
			if subject.Revision != in.OldRevision {
				return biz.NodeError("CONFLICT_REVISION")
			}
			if subject.LifecycleOperationID != 0 {
				p, e := tx.NodeLifecycleOperation.Get(ctx, subject.LifecycleOperationID)
				if e != nil {
					return e
				}
				if p.Status != nodelifecycleoperation.StatusDONE {
					return biz.LifecycleError("BUSY")
				}
			}
		}
		if in.Action == biz.NodeDelete || in.Action == biz.NodeReplace {
			if e = protectL2NodeDeletion(ctx, tx.Client(), subject.ID); e != nil {
				return e
			}
		}
		if in.Action == biz.NodeInitialize || in.Action == biz.NodeReplace {
			if e = protectL2NodeType(ctx, tx.Client(), n.ID, in.Type); e != nil {
				return e
			}
		}
		snapshot, e := r.capture(ctx, tx.Client(), subject)
		if e != nil {
			return e
		}
		if in.Action == biz.NodeEnable {
			previous, e := tx.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.NodeIDEQ(n.ID), nodelifecycleoperation.ActionEQ(nodelifecycleoperation.ActionDISABLE), nodelifecycleoperation.StatusEQ(nodelifecycleoperation.StatusDONE)).Order(nodelifecycleoperation.ByID(sql.OrderDesc())).First(ctx)
			if e == nil {
				snapshot = previous.MemberSnapshot
			} else if !ent.IsNotFound(e) {
				return e
			}
			if refs, ok := r.References.(NodeLifecycleMemberValidator); ok {
				if e = refs.ValidateRestore(ctx, tx.Client(), n.ID, snapshot); e != nil {
					return e
				}
			}
		}
		// A replacement moves the old node's line memberships onto the new one.
		if in.Type == "L2" && (in.Action == biz.NodeInitialize || in.Action == biz.NodeReplace) {
			if e = requireOutsideLines(ctx, tx.Client(), n.ID, in.OldNodeID); e != nil {
				return e
			}
		}
		removing := in.Action == biz.NodeDisable || in.Action == biz.NodeDelete || in.Action == biz.NodeReplace
		var lines *LineGroupRepo
		var previous []packageConnectionLine
		now := r.Nodes.Now()
		if removing {
			lines, previous, e = r.captureLifecyclePackageConnections(ctx, tx.Client(), snapshot, now)
			if e != nil {
				return e
			}
		}
		op, e := tx.NodeLifecycleOperation.Create().SetNodeID(n.ID).SetSourceNodeID(in.OldNodeID).SetAction(nodelifecycleoperation.Action(in.Action)).SetStage("PREPARE").SetRequestRevision(in.Revision).SetSourceRevision(in.OldRevision).SetAreaID(in.AreaID).SetNodeType(in.Type).SetIPMappings(in.IPMappings).SetMemberSnapshot(snapshot).Save(ctx)
		if e != nil {
			return e
		}
		if in.Action == biz.NodeReplace {
			if _, _, _, e = r.replacement(ctx, tx.Client(), op); e != nil {
				return e
			}
		}
		update := tx.Node.UpdateOne(n).SetLifecycleOperationID(op.ID).AddRevision(1)
		switch in.Action {
		case biz.NodeInitialize, biz.NodeReplace:
			update.SetAreaID(in.AreaID).SetType(node.Type(in.Type)).SetStatus(node.StatusENABLED)
		case biz.NodeEnable:
			update.SetStatus(node.StatusENABLED)
		case biz.NodeDisable:
			update.SetStatus(node.StatusDISABLED)
		case biz.NodeDelete:
			update.SetStatus(node.StatusDELETING)
		}
		if e = update.Exec(ctx); e != nil {
			return e
		}
		if in.Action == biz.NodeReplace {
			if e = tx.Node.UpdateOne(subject).SetLifecycleOperationID(op.ID).SetStatus(node.StatusDELETING).AddRevision(1).Exec(ctx); e != nil {
				return e
			}
		}
		if e = recordL2InventoryChangeTx(ctx, tx, "node", n.ID, "L2_NODE_LIFECYCLE_STARTED", r.Nodes.Now()); e != nil {
			return e
		}
		if removing {
			if e = lines.recordPackageConnectionChangesTx(ctx, tx, previous, now); e != nil {
				return e
			}
			if e = r.cancelNodeTasks(ctx, tx, subject.ID); e != nil {
				return e
			}
		}
		if e = r.queue(ctx, tx, op); e != nil {
			return e
		}
		result = op
		return nil
	})
	return result, err
}
func (r *NodeLifecycleRepo) cancelNodeTasks(ctx context.Context, tx *ent.Tx, nodeID uint64) error {
	ids, e := tx.NodeTask.Query().Where(nodetask.NodeIDEQ(nodeID)).IDs(ctx)
	if e != nil {
		return e
	}
	tasks, e := tx.Outbox.Query().Where(outbox.IDIn(ids...), outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY, outbox.StatusRUNNING)).All(ctx)
	if e != nil {
		return e
	}
	for _, task := range tasks {
		if e = tx.SystemTask.UpdateOneID(task.ID).SetCancelRequestedAt(r.Nodes.Now()).Exec(ctx); e != nil {
			return e
		}
		// U-021 running work remains fenced until the Agent result or lease recovery converges.
		if task.Status != outbox.StatusRUNNING {
			if e = finishTaskState(ctx, tx, task, r.Nodes.Now(), "CANCELLED", "NODE_LIFECYCLE_STOPPED"); e != nil {
				return e
			}
		}
	}
	return nil
}
func (r *NodeLifecycleRepo) queue(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
	key := biz.NodeLifecycleEventKey(op.ID, op.Revision)
	raw, e := json.Marshal(lifecyclePayload{OperationID: op.ID})
	if e != nil {
		return e
	}
	sealed, e := r.System.secrets.Seal(biz.NotificationAAD(key), raw)
	if e != nil {
		return e
	}
	task, e := tx.Outbox.Create().SetType(biz.NodeLifecycleTask).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
	if e != nil {
		return e
	}
	if e = RecordSystemTaskTx(ctx, tx, task, biz.TaskOptions{Name: "节点生命周期", ResourceType: "node", ResourceID: strconv.FormatUint(op.NodeID, 10)}); e != nil {
		return e
	}
	if e = tx.NodeLifecycleOperation.UpdateOne(op).SetTaskID(task.ID).Exec(ctx); e != nil {
		return e
	}
	op.TaskID = task.ID
	return nil
}
func (r *NodeLifecycleRepo) requeue(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
	if op.Status == nodelifecycleoperation.StatusDONE {
		return nil
	}
	task, e := tx.Outbox.Get(ctx, op.TaskID)
	if e != nil {
		return e
	}
	if !biz.TaskTerminal(string(task.Status)) {
		return nil
	}
	if e = tx.NodeLifecycleOperation.UpdateOne(op).AddRevision(1).SetStatus(nodelifecycleoperation.StatusPENDING).SetLastError("").Exec(ctx); e != nil {
		return e
	}
	op.Revision++
	op.Status = nodelifecycleoperation.StatusPENDING
	op.LastError = ""
	return r.queue(ctx, tx, op)
}

func (r *NodeLifecycleRepo) jobOperation(ctx context.Context, tx *ent.Tx, job *biz.TaskJob, id uint64) (*ent.NodeLifecycleOperation, error) {
	row, e := taskRowLock(r.System.CustomerRepo, ctx, tx, job.ID)
	if e != nil {
		return nil, e
	}
	if row.Type != biz.NodeLifecycleTask || row.Status != outbox.StatusRUNNING || row.Revision != job.Revision || row.LeaseUntil == nil || !r.Nodes.Now().Before(*row.LeaseUntil) {
		return nil, biz.CustomerError("TASK_LEASE_LOST")
	}
	meta, e := tx.SystemTask.Get(ctx, row.ID)
	if e != nil {
		return nil, e
	}
	if meta.CancelRequestedAt != nil {
		return nil, &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
	}
	op, e := tx.NodeLifecycleOperation.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	if op.TaskID != job.ID || meta.ResourceType != "node" || meta.ResourceID != strconv.FormatUint(op.NodeID, 10) {
		return nil, biz.LifecycleError("INVALID_REQUEST")
	}
	return op, nil
}
func (r *NodeLifecycleRepo) advance(ctx context.Context, job *biz.TaskJob, id uint64, stage string, fn func(context.Context, *ent.Tx, *ent.NodeLifecycleOperation) error) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		op, e := r.jobOperation(ctx, tx, job, id)
		if e != nil {
			return e
		}
		if op.Stage != stage {
			return biz.LifecycleError("CONFLICT_STAGE")
		}
		return fn(ctx, tx, op)
	})
}
func (r *NodeLifecycleRepo) setStage(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation, next string) error {
	return tx.NodeLifecycleOperation.UpdateOne(op).SetStage(next).SetStatus(nodelifecycleoperation.StatusPENDING).SetLastError("").AddRevision(1).Exec(ctx)
}
func (r *NodeLifecycleRepo) Execute(ctx context.Context, job *biz.TaskJob) (err error) {
	if job == nil || job.Kind != biz.NodeLifecycleTask {
		return biz.LifecycleError("INVALID_REQUEST")
	}
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var payload lifecyclePayload
	if e = json.Unmarshal(raw, &payload); e != nil || !biz.ValidNodeID(payload.OperationID) {
		return biz.LifecycleError("INVALID_REQUEST")
	}
	for range 16 {
		if e = ctx.Err(); e != nil {
			return e
		}
		var op *ent.NodeLifecycleOperation
		e = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			var e error
			op, e = r.jobOperation(ctx, tx, job, payload.OperationID)
			return e
		})
		if e != nil {
			return e
		}
		if op.Status == nodelifecycleoperation.StatusDONE {
			return nil
		}
		switch op.Stage {
		case "PREPARE":
			e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
				if op.Action == nodelifecycleoperation.ActionINITIALIZE || op.Action == nodelifecycleoperation.ActionENABLE || op.Action == nodelifecycleoperation.ActionREPLACE {
					if e := r.capacity(ctx, tx.Client()); e != nil {
						return e
					}
					if op.Action == nodelifecycleoperation.ActionREPLACE {
						return r.setStage(ctx, tx, op, "WITHDRAW_DNS")
					}
					return r.setStage(ctx, tx, op, "RESTORE_MEMBERS")
				}
				return r.setStage(ctx, tx, op, "WITHDRAW_DNS")
			})
		case "RESTORE_MEMBERS":
			e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
				if r.References != nil {
					if e := r.References.RestoreMembers(ctx, tx.Client(), op.NodeID, op.MemberSnapshot); e != nil {
						return e
					}
				} else if len(op.MemberSnapshot) > 0 {
					return biz.LifecycleError("ADAPTER_UNAVAILABLE")
				}
				if e := RecordConfigChangeTx(ctx, tx, "node", op.NodeID, "LIFECYCLE_FULL_SYNC", []uint64{op.NodeID}, r.Nodes.Now()); e != nil {
					return e
				}
				state, e := configStateRow(ctx, tx.Client(), op.NodeID, false)
				if e != nil {
					return e
				}
				return tx.NodeLifecycleOperation.UpdateOne(op).SetConfigGeneration(state.RequestedGeneration).SetStage("SYNC_CONFIG").AddRevision(1).Exec(ctx)
			})
		case "WITHDRAW_DNS":
			next := "REVOKE_KEYS"
			if op.Action == nodelifecycleoperation.ActionREPLACE {
				next = "TRANSFER_MEMBERS"
			}
			e = r.dnsStage(ctx, job, op, false, next)
		case "TRANSFER_MEMBERS":
			e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
				_, target, mapping, e := r.replacement(ctx, tx.Client(), op)
				if e != nil {
					return e
				}
				if r.References != nil {
					if e = r.References.TransferMembers(ctx, tx.Client(), op.SourceNodeID, op.NodeID, op.MemberSnapshot, mapping); e != nil {
						return e
					}
				}
				if e = RecordConfigChangeTx(ctx, tx, "node", op.NodeID, "LIFECYCLE_FULL_SYNC", []uint64{op.NodeID}, r.Nodes.Now()); e != nil {
					return e
				}
				state, e := configStateRow(ctx, tx.Client(), op.NodeID, false)
				if e != nil {
					return e
				}
				ips, e := r.ips(ctx, tx.Client(), target.ID)
				if e != nil {
					return e
				}
				mapped, e := biz.ReplacedMembers(op.MemberSnapshot, target.MainIP, lifecycleIPs(ips), mapping)
				if e != nil {
					return e
				}
				return tx.NodeLifecycleOperation.UpdateOne(op).SetMemberSnapshot(mapped).SetConfigGeneration(state.RequestedGeneration).SetStage("SYNC_CONFIG").AddRevision(1).Exec(ctx)
			})
		case "SYNC_CONFIG":
			waiting := false
			e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
				s, e := configStateRow(ctx, tx.Client(), op.NodeID, false)
				if e != nil {
					return e
				}
				if s.BuiltGeneration < op.ConfigGeneration || s.BuiltGeneration < s.RequestedGeneration || s.DesiredVersion == 0 || s.AppliedVersion != s.DesiredVersion || s.Status != configstate.StatusSYNCED {
					waiting = true
					return tx.NodeLifecycleOperation.UpdateOne(op).SetStatus(nodelifecycleoperation.StatusWAITING).SetLastError("CONFIG_NOT_APPLIED").Exec(ctx)
				}
				return tx.NodeLifecycleOperation.UpdateOne(op).SetConfigVersion(s.AppliedVersion).SetStage("ENSURE_KEY").SetStatus(nodelifecycleoperation.StatusPENDING).SetLastError("").AddRevision(1).Exec(ctx)
			})
			if e == nil && waiting {
				return &biz.TaskDeferred{Reason: "CONFIG_NOT_APPLIED", Delay: 5 * time.Second}
			}
		case "ENSURE_KEY":
			if r.Keys == nil {
				e = biz.LifecycleError("KEY_UNAVAILABLE")
			} else {
				e = r.Keys.Ensure(WithNodeESKeyJob(ctx, job), op.NodeID, op.ID)
				if e == nil {
					e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
						return r.setStage(ctx, tx, op, "RESTORE_DNS")
					})
				}
			}
		case "RESTORE_DNS":
			next := "COMPLETE"
			if op.Action == nodelifecycleoperation.ActionREPLACE {
				next = "REVOKE_KEYS"
			}
			e = r.dnsStage(ctx, job, op, true, next)
		case "REVOKE_KEYS":
			subject := op.NodeID
			if op.Action == nodelifecycleoperation.ActionREPLACE {
				subject = op.SourceNodeID
			}
			if r.Keys == nil {
				e = biz.LifecycleError("KEY_UNAVAILABLE")
			} else {
				e = r.Keys.Revoke(WithNodeESKeyJob(ctx, job), subject)
				if e == nil {
					next := "COMPLETE"
					if op.Action == nodelifecycleoperation.ActionDELETE || op.Action == nodelifecycleoperation.ActionREPLACE {
						next = "DELETE_FINALIZE"
					}
					e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
						return r.setStage(ctx, tx, op, next)
					})
				}
			}
		case "DELETE_FINALIZE":
			e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
				subject := op.NodeID
				if op.Action == nodelifecycleoperation.ActionREPLACE {
					subject = op.SourceNodeID
				}
				if e := protectL2NodeDeletion(ctx, tx.Client(), subject); e != nil {
					return e
				}
				if r.References != nil {
					if e := r.References.DeleteMonitorTargets(ctx, tx.Client(), subject); e != nil {
						return e
					}
				} else if e := checkLifecycleReferenceTables(ctx, tx.Client(), r.Nodes.driver); e != nil {
					return e
				}
				if e := tx.NodeAgent.Update().Where(nodeagent.NodeIDEQ(subject), nodeagent.CredentialRevokedAtIsNil()).SetCredentialRevokedAt(r.Nodes.Now()).SetOnline(false).Exec(ctx); e != nil {
					return e
				}
				return r.setStage(ctx, tx, op, "COMPLETE")
			})
		case "COMPLETE":
			if r.Firewall != nil {
				if e = r.Firewall.Sync(WithNodeESKeyJob(ctx, job)); e != nil {
					return errors.Join(e, r.recordFailure(ctx, job, op.ID, e))
				}
			}
			e = r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation) error {
				now := r.Nodes.Now()
				var lines *LineGroupRepo
				var previous []packageConnectionLine
				if op.Action == nodelifecycleoperation.ActionENABLE || op.Action == nodelifecycleoperation.ActionREPLACE {
					var err error
					lines, previous, err = r.captureLifecyclePackageConnections(ctx, tx.Client(), op.MemberSnapshot, now)
					if err != nil {
						return err
					}
				}
				// U-033: retain the counted inventory until every required external confirmation completed.
				if op.Action == nodelifecycleoperation.ActionDELETE || op.Action == nodelifecycleoperation.ActionREPLACE {
					subject := op.NodeID
					if op.Action == nodelifecycleoperation.ActionREPLACE {
						subject = op.SourceNodeID
					}
					if e := tx.Node.UpdateOneID(subject).SetDeletedAt(r.Nodes.Now()).SetStatus(node.StatusDELETING).AddRevision(1).Exec(ctx); e != nil {
						return e
					}
				}
				if e := tx.NodeLifecycleOperation.UpdateOne(op).SetStage("DONE").SetStatus(nodelifecycleoperation.StatusDONE).SetCompletedAt(r.Nodes.Now()).SetLastError("").AddRevision(1).Exec(ctx); e != nil {
					return e
				}
				if e := lines.recordPackageConnectionChangesTx(ctx, tx, previous, now); e != nil {
					return e
				}
				return recordL2InventoryChangeTx(ctx, tx, "node", op.NodeID, "L2_NODE_LIFECYCLE_COMPLETED", r.Nodes.Now())
			})
		default:
			return biz.LifecycleError("INVALID_STATE")
		}
		if e != nil {
			return errors.Join(e, r.recordFailure(ctx, job, op.ID, e))
		}
	}
	return &biz.TaskDeferred{Reason: "LIFECYCLE_CONTINUE", Delay: time.Second}
}

// dnsStage commits durable DNS work before deferring; it never rolls back queued intent
// merely because the independent DNS worker has not confirmed readback yet.
func (r *NodeLifecycleRepo) dnsStage(ctx context.Context, job *biz.TaskJob, op *ent.NodeLifecycleOperation, restore bool, next string) error {
	waiting := false
	err := r.advance(ctx, job, op.ID, op.Stage, func(ctx context.Context, tx *ent.Tx, current *ent.NodeLifecycleOperation) error {
		if restore {
			if e := r.capacity(ctx, tx.Client()); e != nil {
				return e
			}
			s, e := configStateRow(ctx, tx.Client(), current.NodeID, false)
			if e != nil {
				return e
			}
			if s.Status != configstate.StatusSYNCED || s.AppliedVersion != s.DesiredVersion || s.AppliedVersion < current.ConfigVersion {
				return biz.LifecycleError("CONFIG_CHANGED")
			}
		} else if current.Action == nodelifecycleoperation.ActionREPLACE {
			if _, _, _, e := r.replacement(ctx, tx.Client(), current); e != nil {
				return e
			}
		}
		if refs, ok := r.References.(NodeLifecycleDNSTransactions); ok {
			ready, e := refs.PrepareDNSTx(ctx, tx, current, restore)
			if e != nil {
				return e
			}
			if !ready {
				waiting = true
				_, e = r.jobOperation(ctx, tx, job, current.ID)
				return e
			}
		} else {
			subject := current.NodeID
			if !restore && current.Action == nodelifecycleoperation.ActionREPLACE {
				subject = current.SourceNodeID
			}
			n, e := nodeRow(ctx, tx.Client(), subject)
			if e != nil {
				return e
			}
			ips, e := r.ips(ctx, tx.Client(), subject)
			if e != nil {
				return e
			}
			if r.References == nil {
				if len(current.MemberSnapshot) > 0 {
					return biz.LifecycleError("ADAPTER_UNAVAILABLE")
				}
				if e = checkLifecycleReferenceTables(ctx, tx.Client(), r.Nodes.driver); e != nil {
					return e
				}
			} else if restore {
				if e = r.References.RestoreDNS(ctx, current.ID, n, ips, current.MemberSnapshot); e != nil {
					return e
				}
			} else if e = r.References.Withdraw(ctx, current.ID, n, ips, current.MemberSnapshot); e != nil {
				return e
			}
		}
		if _, e := r.jobOperation(ctx, tx, job, current.ID); e != nil {
			return e
		}
		return r.setStage(ctx, tx, current, next)
	})
	if err == nil && waiting {
		return &biz.TaskDeferred{Reason: "DNS_READBACK_PENDING", Delay: 5 * time.Second}
	}
	return err
}

func (r *NodeLifecycleRepo) recordFailure(ctx context.Context, job *biz.TaskJob, id uint64, cause error) error {
	if biz.IsLicenseReadOnly(cause) || ctx.Err() != nil {
		return nil
	}
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		op, e := r.jobOperation(ctx, tx, job, id)
		if e != nil {
			return e
		}
		return tx.NodeLifecycleOperation.UpdateOne(op).SetStatus(nodelifecycleoperation.StatusWAITING).SetLastError("LIFECYCLE_STAGE_FAILED").Exec(ctx)
	})
}

// AuthorizeNodeLifecycleKey is checked inside BOTH key intent and key publication transactions.
func AuthorizeNodeLifecycleKey(ctx context.Context, c *ent.Client, nodeID, operationID uint64, now time.Time) error {
	n, e := nodeRow(ctx, c, nodeID)
	if e != nil {
		return e
	}
	if n.LifecycleOperationID != operationID || n.Status != node.StatusENABLED {
		return biz.LifecycleError("CONFLICT_STAGE")
	}
	op, e := c.NodeLifecycleOperation.Get(ctx, operationID)
	if e != nil {
		return e
	}
	if op.NodeID != nodeID || op.Stage != "ENSURE_KEY" || op.Status == nodelifecycleoperation.StatusDONE {
		return biz.LifecycleError("CONFLICT_STAGE")
	}
	task, e := c.Outbox.Get(ctx, op.TaskID)
	if e != nil {
		return e
	}
	if task.Type != biz.NodeLifecycleTask || task.Status != outbox.StatusRUNNING || task.LeaseUntil == nil || !now.Before(*task.LeaseUntil) {
		return biz.CustomerError("TASK_LEASE_LOST")
	}
	return nil
}

func nodeAllowsTasks(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	n, e := nodeRow(ctx, c, id)
	if e != nil {
		return false, e
	}
	if n.Status != node.StatusENABLED {
		return false, nil
	}
	if n.LifecycleOperationID == 0 {
		return true, nil
	}
	op, e := c.NodeLifecycleOperation.Get(ctx, n.LifecycleOperationID)
	if e != nil {
		return false, e
	}
	return op.Status == nodelifecycleoperation.StatusDONE, nil
}

// Resume continues the same durable operation after a cancelled/failed task.
// It never rolls back completed external effects, revives a deleted node, or
// creates a second membership snapshot / key generation for the same operation.
func (r *NodeLifecycleRepo) Resume(ctx context.Context, nodeID, operationID uint64) (result *ent.NodeLifecycleOperation, err error) {
	if !biz.ValidNodeID(nodeID) || !biz.ValidNodeID(operationID) {
		return nil, biz.LifecycleError("INVALID_REQUEST")
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := tx.Node.Get(ctx, nodeID)
		if ent.IsNotFound(e) {
			return biz.LifecycleError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if n.LifecycleOperationID != operationID {
			return biz.LifecycleError("CONFLICT_STAGE")
		}
		op, e := tx.NodeLifecycleOperation.Get(ctx, operationID)
		if e != nil {
			return e
		}
		if op.NodeID != nodeID && op.SourceNodeID != nodeID {
			return biz.LifecycleError("NOT_FOUND")
		}
		if e = r.requeue(ctx, tx, op); e != nil {
			return e
		}
		result = op
		return nil
	})
	return result, err
}

// TaskStatus is advisory for the progress view. Resume rechecks the active
// operation and terminal task under the inventory fence before changing state.
func (r *NodeLifecycleRepo) TaskStatus(ctx context.Context, op *ent.NodeLifecycleOperation) (string, error) {
	if op == nil || op.TaskID == 0 {
		return "", nil
	}
	task, err := r.Nodes.client.Outbox.Get(appViewer.NewSystemViewerContext(ctx), op.TaskID)
	if err != nil {
		return "", err
	}
	return string(task.Status), nil
}
