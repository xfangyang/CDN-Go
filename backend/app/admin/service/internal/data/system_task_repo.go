package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitordnsfence"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodetask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"cdn-go/pkg/listquery"
	"context"
	"entgo.io/ent/dialect/sql"
	"errors"
	"fmt"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	entFilter "github.com/tx7do/go-crud/entgo/filter"
	"google.golang.org/protobuf/types/known/timestamppb"
	"slices"
	"time"
)

// RecordSystemTaskTx must share the business/outbox transaction. The outbox owns all state.
func RecordSystemTaskTx(ctx context.Context, tx *ent.Tx, row *ent.Outbox, opts biz.TaskOptions) error {
	if !slices.Contains(biz.TaskTypes, row.Type) && row.Type != biz.NodeTaskOutboxType {
		return biz.CustomerError("TASK_TYPE_UNREGISTERED")
	}
	if opts.Name == "" {
		opts.Name = row.Type
	}
	graph := map[uint64][]uint64{}
	if len(opts.DependsOn) > 0 {
		all, err := tx.SystemTask.Query().All(ctx)
		if err != nil {
			return err
		}
		for _, m := range all {
			graph[m.ID] = m.DependsOn
		}
	}
	if err := biz.ValidateTaskGraph(row.ID, opts.DependsOn, graph); err != nil {
		return err
	}
	return tx.SystemTask.Create().SetID(row.ID).SetOutboxID(row.ID).SetIdempotencyKey(row.EventKey).SetName(opts.Name).SetType(row.Type).SetResourceType(opts.ResourceType).SetResourceID(opts.ResourceID).SetDependsOn(opts.DependsOn).SetPriority(opts.Priority).SetFailureAlert(opts.FailureAlert).Exec(ctx)
}

func taskRowLock(r *CustomerRepo, ctx context.Context, tx *ent.Tx, id uint64) (*ent.Outbox, error) {
	return lockOutboxTaskRow(ctx, tx, r.driver, id)
}

func lockOutboxTaskRow(ctx context.Context, tx *ent.Tx, driver string, id uint64) (*ent.Outbox, error) {
	q := tx.Outbox.Query().Where(outbox.IDEQ(id))
	if driver == "postgres" {
		q.ForUpdate()
	}
	return q.Only(ctx)
}

// ClaimTask is shared by all code-registered executors. Redis only wakes this database scan.
func (r *SystemRepo) ClaimTask(ctx context.Context, now time.Time, kinds []string) (*biz.TaskJob, error) {
	return r.claimTask(ctx, now, kinds, 0)
}

func (r *SystemRepo) claimTask(ctx context.Context, now time.Time, kinds []string, nodeID uint64) (job *biz.TaskJob, err error) {
	ctx = biz.WithTaskLifecycle(ctx)
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.Outbox.Query().Where(outbox.Or(outbox.And(outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY), outbox.NextAttemptAtLTE(now)), outbox.And(outbox.StatusEQ(outbox.StatusRUNNING), outbox.LeaseUntilLTE(now))))
		if len(kinds) > 0 {
			q.Where(outbox.TypeIn(kinds...))
		}
		if nodeID == 0 {
			q.Where(outbox.TypeNEQ(biz.NodeTaskOutboxType))
		} else {
			agent := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(nodeID), nodeagent.CredentialRevokedAtIsNil())
			if r.driver == "postgres" {
				agent.ForUpdate()
			}
			if _, e := agent.Only(ctx); e != nil {
				if ent.IsNotFound(e) {
					return biz.AgentError("AUTHENTICATION_FAILED")
				}
				return e
			}
			enabled, e := nodeAllowsTasks(ctx, tx.Client(), nodeID)
			if e != nil {
				return e
			}
			if !enabled {
				return nil
			}
			q.Where(outbox.TypeEQ(biz.NodeTaskOutboxType)).Modify(func(s *sql.Selector) {
				t := sql.Table(nodetask.Table)
				s.Join(t).On(s.C(outbox.FieldID), t.C(nodetask.FieldOutboxID)).Where(sql.EQ(t.C(nodetask.FieldNodeID), nodeID))
			})
		}
		q.Modify(func(s *sql.Selector) {
			t := sql.Table(systemtask.Table)
			s.Join(t).On(s.C(outbox.FieldID), t.C(systemtask.FieldOutboxID))
			s.OrderBy(sql.Desc(t.C(systemtask.FieldPriority)), sql.Asc(s.C(outbox.FieldID)))
		})
		// Order candidates without locking the whole queue. Each worker locks and rechecks one row.
		ids, e := q.IDs(ctx)
		if e != nil {
			return e
		}
		for _, id := range ids {
			candidate := tx.Outbox.Query().Where(outbox.IDEQ(id), outbox.Or(outbox.And(outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY), outbox.NextAttemptAtLTE(now)), outbox.And(outbox.StatusEQ(outbox.StatusRUNNING), outbox.LeaseUntilLTE(now))))
			if r.driver == "postgres" {
				candidate.ForUpdate(sql.WithLockAction(sql.SkipLocked))
			}
			row, e := candidate.Only(ctx)
			if ent.IsNotFound(e) {
				continue
			}
			if e != nil {
				return e
			}
			meta, e := tx.SystemTask.Get(ctx, row.ID)
			if e != nil {
				return e
			}
			var switchTask packageSwitchTask
			retryClock := now
			if row.Type == biz.PackageSwitchJob {
				switchTask, e = loadPackageSwitchTask(ctx, tx.Client(), row, meta)
				if e != nil {
					return e
				}
				handled, e := settlePackageSwitchTask(ctx, tx, row, meta, switchTask, now)
				if e != nil {
					return e
				}
				if handled {
					continue
				}
				retryClock = switchTask.failureClock(now)
			}
			monitorWait, e := r.monitorTaskWaitReason(ctx, tx.Client(), row)
			if e != nil {
				return e
			}
			if monitorWait != "" && meta.CancelRequestedAt == nil {
				if e = r.waitForLicense(ctx, tx, meta, now); e != nil {
					return e
				}
				if e = tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError(monitorWait).SetNextAttemptAt(now.Add(5 * time.Second)).AddRevision(1).Exec(ctx); e != nil {
					return e
				}
				continue
			}
			writable, recovery, e := r.taskWritable(ctx, tx.Client(), row)
			if e != nil {
				return e
			}
			if !writable {
				if e = r.waitForLicense(ctx, tx, meta, now); e != nil {
					return e
				}
				if row.Status == outbox.StatusRUNNING { // Expired paused lease: return it to a waiting state without charging a new attempt.
					if e = tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError("LICENSE_READ_ONLY").AddRevision(1).Exec(ctx); e != nil {
						return e
					}
				} else if e = tx.Outbox.UpdateOneID(row.ID).SetLastError("LICENSE_READ_ONLY").Exec(ctx); e != nil {
					return e
				}
				continue
			}
			if e = r.resumeAfterLicense(ctx, tx, meta, now); e != nil {
				return e
			}
			if meta.CancelRequestedAt != nil {
				if e = switchTask.lastError(ctx, tx, packageSwitchTaskCancelled, false); e != nil {
					return e
				}
				if e = finishTaskState(ctx, tx, row, now, "CANCELLED", "TASK_CANCELLED"); e != nil {
					return e
				}
				continue
			}
			states := make([]string, 0, len(meta.DependsOn))
			for _, id := range meta.DependsOn {
				dependency, e := tx.Outbox.Get(ctx, id)
				if e != nil {
					return e
				}
				states = append(states, string(dependency.Status))
			}
			ready, reason := biz.TaskDependencies(states)
			if reason != "" {
				if e = finishTaskState(ctx, tx, row, now, "CANCELLED", reason); e != nil {
					return e
				}
				continue
			}
			if !ready {
				continue
			}
			if taskRetryExpired(retryClock, row.FirstFailedAt, meta) {
				if e = r.failTaskTx(ctx, tx, row, meta, switchTask, now); e != nil {
					return e
				}
				continue
			}
			if !slices.Contains(biz.TaskTypes, row.Type) && row.Type != biz.NodeTaskOutboxType {
				return biz.CustomerError("TASK_TYPE_UNREGISTERED")
			}
			if e = tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRUNNING).SetLeaseUntil(now.Add(biz.TaskLease)).AddAttempts(1).AddRevision(1).Exec(ctx); e != nil {
				return e
			}
			if meta.StartedAt == nil {
				if e = tx.SystemTask.UpdateOneID(row.ID).SetStartedAt(now).Exec(ctx); e != nil {
					return e
				}
			}
			job = &biz.TaskJob{Recovery: recovery, ID: row.ID, Revision: row.Revision + 1, Kind: row.Type, Attempts: row.Attempts + 1}
			return nil
		}
		return nil
	})
	return job, err
}
func finishTaskState(ctx context.Context, tx *ent.Tx, row *ent.Outbox, now time.Time, state, reason string) error {
	return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.Status(state)).SetCompletedAt(now).ClearLeaseUntil().SetLastError(reason).AddRevision(1).Exec(ctx)
}

// Checkpoint renews only a still-owned lease. A stale worker cannot resume after reclamation.
func (r *SystemRepo) CheckpointTask(ctx context.Context, job *biz.TaskJob, now time.Time) (stop bool, err error) {
	ctx = biz.WithTaskLifecycle(ctx)
	if job == nil || job.ID == 0 {
		return false, biz.CustomerError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := taskRowLock(r.CustomerRepo, ctx, tx, job.ID)
		if e != nil {
			return e
		}
		if row.Status != outbox.StatusRUNNING || row.Revision != job.Revision || row.LeaseUntil == nil || !now.Before(*row.LeaseUntil) {
			return biz.CustomerError("TASK_LEASE_LOST")
		}
		meta, e := tx.SystemTask.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		writable, _, e := r.taskWritable(ctx, tx.Client(), row)
		if e != nil {
			return e
		}
		if !writable {
			return biz.LicenseDenied()
		}
		stop = meta.CancelRequestedAt != nil
		return tx.Outbox.UpdateOneID(row.ID).SetLeaseUntil(now.Add(biz.TaskLease)).Exec(ctx)
	})
	return stop, err
}
func (r *SystemRepo) FinishTask(ctx context.Context, job *biz.TaskJob, now time.Time, runErr error, cancelReason string) error {
	ctx = biz.WithTaskLifecycle(ctx)
	if job == nil || job.ID == 0 {
		return biz.CustomerError("INVALID_REQUEST")
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return r.finishTaskTx(ctx, tx, job, now, runErr, cancelReason)
	})
}
func (r *SystemRepo) finishTaskTx(ctx context.Context, tx *ent.Tx, job *biz.TaskJob, now time.Time, runErr error, cancelReason string) error {
	row, err := taskRowLock(r.CustomerRepo, ctx, tx, job.ID)
	if err != nil {
		return err
	}
	if row.Status != outbox.StatusRUNNING || row.Revision != job.Revision || row.LeaseUntil == nil || !now.Before(*row.LeaseUntil) {
		return biz.CustomerError("CONFLICT_REVISION")
	}
	meta, err := tx.SystemTask.Get(ctx, row.ID)
	if err != nil {
		return err
	}
	var switchTask packageSwitchTask
	retryClock := now
	if row.Type == biz.PackageSwitchJob {
		switchTask, err = loadPackageSwitchTask(ctx, tx.Client(), row, meta)
		if err != nil {
			return err
		}
		if handled, err := settlePackageSwitchTask(ctx, tx, row, meta, switchTask, now); handled || err != nil {
			return err
		}
		retryClock = switchTask.failureClock(now)
		if runErr == nil {
			// The worker must commit the completed phase before acknowledging success.
			runErr = packageSwitchInvalidState()
		}
	}
	var paused *biz.TaskPaused
	if errors.As(runErr, &paused) || biz.IsLicenseReadOnly(runErr) {
		if err = r.waitForLicense(ctx, tx, meta, now); err != nil {
			return err
		}
		return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError("LICENSE_READ_ONLY").SetNextAttemptAt(now).AddRevision(1).Exec(ctx)
	}
	if cancelReason == "" && meta.CancelRequestedAt != nil && errors.Is(runErr, context.Canceled) {
		cancelReason = "TASK_CANCELLED"
	}
	if cancelReason != "" {
		if cancelReason == "TASK_CANCELLED" {
			if err = switchTask.lastError(ctx, tx, packageSwitchTaskCancelled, false); err != nil {
				return err
			}
		}
		return finishTaskState(ctx, tx, row, now, "CANCELLED", cancelReason)
	}
	var deferred *biz.TaskDeferred
	if biz.TaskSupportsDeferred(row.Type) && errors.As(runErr, &deferred) {
		// U-063: only registered monitor work may suspend its failure window at the evidence/gate fence.
		if (row.Type == biz.DNSRecordTaskType || row.Type == biz.MonitorConvergeTask) && (deferred.Reason == "MONITOR_SWITCH_DISABLED" || deferred.Reason == "MONITOR_EVIDENCE_WAIT") {
			owned := row.Type == biz.MonitorConvergeTask
			if !owned {
				owned, err = tx.MonitorDNSFence.Query().Where(monitordnsfence.OutboxIDEQ(row.ID)).Exist(ctx)
				if err != nil {
					return err
				}
			}
			if owned {
				if err = r.waitForLicense(ctx, tx, meta, now); err != nil {
					return err
				}
				attempts := row.Attempts
				if attempts > 0 {
					attempts--
				}
				return tx.Outbox.UpdateOneID(row.ID).SetAttempts(attempts).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError(deferred.Reason).SetNextAttemptAt(now.Add(5 * time.Second)).AddRevision(1).Exec(ctx)
			}
		}
		// U-021 dependency waits do not create failures or reset a prior real failure deadline.
		if row.FirstFailedAt != nil && taskRetryExpired(retryClock, row.FirstFailedAt, meta) {
			return r.failTaskTx(ctx, tx, row, meta, switchTask, now)
		}
		delay := deferred.Delay
		if delay < time.Second || delay > time.Minute {
			delay = 5 * time.Second
		}
		reason := row.Type + "_DEPENDENCY_WAIT"
		if row.Type == biz.PackageSwitchJob {
			reason = deferred.Reason
		}
		return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError(reason).SetNextAttemptAt(now.Add(delay)).AddRevision(1).Exec(ctx)
	}
	var upgradeFailed *biz.UpgradeFailed
	if row.Type == biz.NodeUpgradeTask && errors.As(runErr, &upgradeFailed) {
		if err = tx.SystemTask.UpdateOneID(row.ID).AddFailures(1).Exec(ctx); err != nil {
			return err
		}
		if err = finishTaskState(ctx, tx, row, now, "FAILED", "NODE_UPGRADE_FAILED"); err != nil {
			return err
		}
		return r.queueTaskFailureAlert(ctx, tx, row.ID, now)
	}
	// A returned success means effects completed; a racing cancel request cannot undo it.
	if runErr == nil {
		if row.Type == "MAIL" {
			sealed, e := r.secrets.Seal("master:mail-outbox:"+row.EventKey, []byte("{}"))
			if e != nil {
				return e
			}
			if e = tx.Outbox.UpdateOneID(row.ID).SetPayloadCiphertext(sealed).Exec(ctx); e != nil {
				return e
			}
		}
		return finishTaskState(ctx, tx, row, now, "SUCCEEDED", "")
	}
	if err = tx.SystemTask.UpdateOneID(row.ID).AddFailures(1).Exec(ctx); err != nil {
		return err
	}
	if taskRetryExpired(retryClock, row.FirstFailedAt, meta) {
		return r.failTaskTx(ctx, tx, row, meta, switchTask, now)
	}
	reason := "NOTIFICATION_DELIVERY_FAILED"
	if row.Type == biz.DNSRecordTaskType {
		reason = "DNS_RECORD_FAILED"
	}
	if row.Type == biz.PackageDNSJob {
		reason = "PACKAGE_DNS_FAILED"
	}
	if row.Type == biz.NodeLifecycleTask {
		reason = "NODE_LIFECYCLE_FAILED"
	}
	if row.Type == biz.TelemetryTask || row.Type == biz.MonitorProjectionTask {
		reason = "ES_PROJECTION_FAILED"
	}
	if row.Type == biz.MonitorConvergeTask {
		reason = "MONITOR_CONVERGE_FAILED"
	}
	if row.Type == biz.ESFirewallTask {
		reason = "ES_FIREWALL_SYNC_FAILED"
	}
	if row.Type == biz.ConfigBuildTask {
		reason = "CONFIG_BUILD_FAILED"
	}
	if row.Type == biz.NodeTaskOutboxType {
		reason = "NODE_TASK_FAILED"
	}
	if row.Type == "MAIL" {
		reason = "SMTP_DELIVERY_FAILED"
	}
	attempt := row.Attempts
	if row.Type == biz.PackageSwitchJob {
		reason = "PACKAGE_SWITCH_FAILED"
		attempt = meta.Failures + 1
		if err = switchTask.lastError(ctx, tx, reason, false); err != nil {
			return err
		}
	}
	delay := biz.MailRetryDelay(attempt)
	if errors.Is(runErr, biz.ErrESUnconfigured) {
		reason, delay = esUnconfiguredRetry()
	}
	u := tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError(reason).SetNextAttemptAt(now.Add(delay)).AddRevision(1)
	if row.FirstFailedAt == nil {
		if err = tx.SystemTask.UpdateOneID(meta.ID).SetLicenseWaitNanoseconds(0).ClearLicenseWaitStartedAt().Exec(ctx); err != nil {
			return err
		}
		u.SetFirstFailedAt(now)
	}
	return u.Exec(ctx)
}
func (r *SystemRepo) failTaskTx(ctx context.Context, tx *ent.Tx, row *ent.Outbox, meta *ent.SystemTask, switchTask packageSwitchTask, now time.Time) error {
	reason := "NOTIFICATION_RETRY_DEADLINE"
	if row.Type == biz.DNSRecordTaskType {
		reason = "DNS_RECORD_RETRY_DEADLINE"
	}
	if row.Type == biz.PackageDNSJob {
		reason = "PACKAGE_DNS_RETRY_DEADLINE"
	}
	if row.Type == biz.NodeLifecycleTask {
		reason = "NODE_LIFECYCLE_RETRY_DEADLINE"
	}
	if row.Type == biz.TelemetryTask || row.Type == biz.MonitorProjectionTask {
		reason = "ES_PROJECTION_RETRY_DEADLINE"
	}
	if row.Type == biz.MonitorConvergeTask {
		reason = "MONITOR_CONVERGE_RETRY_DEADLINE"
	}
	if row.Type == biz.ESFirewallTask {
		reason = "ES_FIREWALL_RETRY_DEADLINE"
	}
	if row.Type == biz.ConfigBuildTask {
		reason = "CONFIG_BUILD_RETRY_DEADLINE"
	}
	if row.Type == biz.NodeTaskOutboxType {
		reason = "NODE_TASK_RETRY_DEADLINE"
	}
	if row.Type == "MAIL" {
		reason = "MAIL_RETRY_DEADLINE"
	}
	if row.Type == biz.PackageSwitchJob {
		reason = "PACKAGE_SWITCH_RETRY_DEADLINE"
		if switchTask.change != nil && switchTask.change.Status == packagechange.StatusCANCELLED {
			reason = "PACKAGE_SWITCH_CLEANUP_RETRY_DEADLINE"
		}
		if err := switchTask.lastError(ctx, tx, reason, true); err != nil {
			return err
		}
	}
	if err := finishTaskState(ctx, tx, row, now, "FAILED", reason); err != nil {
		return err
	}
	if meta.FailureAlert {
		return nil
	} // No recursive alert when alert delivery itself fails.
	return r.queueTaskFailureAlert(ctx, tx, row.ID, now)
}

func (r *SystemRepo) CancelTask(ctx context.Context, req *pb.CancelSystemTaskRequest) (*pb.CdnSystemTask, error) {
	if req == nil || req.Id == 0 || req.Revision == 0 {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	err := r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := taskRowLock(r.CustomerRepo, ctx, tx, req.Id)
		if ent.IsNotFound(e) {
			return biz.CustomerError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if biz.TaskTerminal(string(row.Status)) {
			return nil
		}
		if row.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		now := r.Now()
		if e = tx.SystemTask.UpdateOneID(row.ID).SetCancelRequestedAt(now).Exec(ctx); e != nil {
			return e
		}
		if row.Status == outbox.StatusRUNNING {
			return nil
		} // Do not invalidate the active worker's fence.
		if row.Type == biz.PackageSwitchJob {
			meta, err := tx.SystemTask.Get(ctx, row.ID)
			if err != nil {
				return err
			}
			task, err := loadPackageSwitchTask(ctx, tx.Client(), row, meta)
			if err != nil {
				return err
			}
			if task.change != nil && task.done() {
				return finishTaskState(ctx, tx, row, now, "SUCCEEDED", "")
			}
			if err = task.lastError(ctx, tx, packageSwitchTaskCancelled, false); err != nil {
				return err
			}
		}
		return finishTaskState(ctx, tx, row, now, "CANCELLED", "TASK_CANCELLED")
	})
	if err != nil {
		return nil, err
	}
	return r.GetSystemTask(ctx, req.Id)
}
func systemTaskDTO(meta *ent.SystemTask, row *ent.Outbox, now time.Time) *pb.CdnSystemTask {
	dto := &pb.CdnSystemTask{Id: meta.ID, IdempotencyKey: meta.IdempotencyKey, Name: meta.Name, Type: meta.Type, ResourceType: meta.ResourceType, ResourceId: meta.ResourceID, DependsOn: meta.DependsOn, Priority: meta.Priority, Status: string(row.Status), Attempts: row.Attempts, Failures: meta.Failures, NextAttemptAt: timestamppb.New(row.NextAttemptAt), LastError: row.LastError, Revision: row.Revision, CreatedAt: timestamppb.New(meta.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if meta.StartedAt != nil {
		dto.StartedAt = timestamppb.New(*meta.StartedAt)
		end := now
		if row.CompletedAt != nil {
			end = *row.CompletedAt
		}
		dto.DurationMs = max(0, end.Sub(*meta.StartedAt).Milliseconds())
	}
	if meta.CancelRequestedAt != nil {
		dto.CancelRequestedAt = timestamppb.New(*meta.CancelRequestedAt)
	}
	if row.FirstFailedAt != nil {
		dto.FirstFailedAt = timestamppb.New(*row.FirstFailedAt)
	}
	if row.CompletedAt != nil {
		dto.CompletedAt = timestamppb.New(*row.CompletedAt)
	}
	return dto
}
func (r *SystemRepo) GetSystemTask(ctx context.Context, id uint64) (*pb.CdnSystemTask, error) {
	meta, err := r.client.SystemTask.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	row, err := r.client.Outbox.Get(ctx, meta.OutboxID)
	if err != nil {
		return nil, err
	}
	return systemTaskDTO(meta, row, r.Now()), nil
}
func (r *SystemRepo) ListSystemTasks(ctx context.Context, req *paging.PagingRequest) (*pb.ListSystemTasksResponse, error) {
	return r.listSystemTasks(ctx, req)
}

func (r *SystemRepo) listSystemTasks(ctx context.Context, req *paging.PagingRequest, scope ...predicate.SystemTask) (*pb.ListSystemTasksResponse, error) {
	fields := []string{"id", "name", "type", "resource_type", "resource_id", "priority", "status", "created_at"}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: []string{"id", "priority", "created_at"}, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	err = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		if c.Field != "status" {
			return nil
		}
		selectors, e := entFilter.NewStructuredFilter().BuildSelectors(&paging.FilterExpr{Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{c}})
		if e != nil {
			return e
		}
		ids, e := r.client.Outbox.Query().Modify(selectors...).IDs(ctx)
		if e != nil {
			return e
		}
		values := []string{"0"}
		for _, id := range ids {
			values = append(values, fmt.Sprint(id))
		}
		*c = paging.FilterCondition{Field: "outbox_id", Op: paging.Operator_IN, Values: values}
		return nil
	})
	if err != nil {
		return nil, err
	}
	repo := crud.NewRepository[ent.SystemTaskQuery, ent.SystemTaskSelect, ent.SystemTaskCreate, ent.SystemTaskCreateBulk, ent.SystemTaskUpdate, ent.SystemTaskUpdateOne, ent.SystemTaskDelete, predicate.SystemTask, pb.CdnSystemTask, ent.SystemTask](systemMapper[pb.CdnSystemTask, ent.SystemTask]())
	q := r.client.SystemTask.Query().Where(scope...)
	// 默认顺序只在请求没有指定排序时使用：先加上它会盖过页面要求的顺序。
	// The default order applies only when the request asks for none; adding it first would override the request.
	if checked.GetOrderBy() == "" && len(checked.GetSorting()) == 0 {
		q.Order(ent.Desc(systemtask.FieldPriority), ent.Asc(systemtask.FieldID))
	}
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.CdnSystemTask, 0, len(ret.Items))
	for _, d := range ret.Items {
		item, e := r.GetSystemTask(ctx, d.Id)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	return &pb.ListSystemTasksResponse{Items: items, Total: ret.Total}, nil
}

// esUnconfiguredRetry: nothing to fix by retrying soon, so wait until an operator configures Elasticsearch.
func esUnconfiguredRetry() (string, time.Duration) {
	return "ES_UNCONFIGURED", biz.ESUnconfiguredRetryDelay
}
