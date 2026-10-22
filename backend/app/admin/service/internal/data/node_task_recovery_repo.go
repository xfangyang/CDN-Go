package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/nodetask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"context"
	"entgo.io/ent/dialect/sql"
	"time"
)

// RecoverCancelledNodeTasks closes only cancelled Agent work whose lease has
// expired. Master dispatch cannot claim NODE_TASK, and stopped/deleted Agents
// cannot poll to recover it. This never dispatches work or writes a node/result.
// U-021 / R-NODE-02/03: an unexpired lease retains its in-flight result fence.
func (r *SystemRepo) RecoverCancelledNodeTasks(ctx context.Context, now time.Time) (closed int, err error) {
	ctx = biz.WithTaskLifecycle(ctx)
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		// CustomerRepo.transaction acquires the shared license row before any outbox
		// lock, including read-only task bookkeeping; do not call GuardBusiness here.
		ids, e := tx.Outbox.Query().Where(outbox.TypeEQ(biz.NodeTaskOutboxType), outbox.StatusEQ(outbox.StatusRUNNING), outbox.LeaseUntilNotNil(), outbox.LeaseUntilLTE(now)).Modify(func(s *sql.Selector) {
			meta := sql.Table(systemtask.Table)
			s.Join(meta).On(s.C(outbox.FieldID), meta.C(systemtask.FieldOutboxID)).Where(sql.NotNull(meta.C(systemtask.FieldCancelRequestedAt)))
			agent := sql.Table(nodetask.Table)
			s.Join(agent).On(s.C(outbox.FieldID), agent.C(nodetask.FieldOutboxID))
		}).Order(outbox.ByID()).IDs(ctx)
		if e != nil {
			return e
		}
		for _, id := range ids {
			row, e := taskRowLock(r.CustomerRepo, ctx, tx, id)
			if ent.IsNotFound(e) {
				continue
			}
			if e != nil {
				return e
			}
			if row.Type != biz.NodeTaskOutboxType || row.Status != outbox.StatusRUNNING || row.LeaseUntil == nil || now.Before(*row.LeaseUntil) {
				continue
			}
			meta, e := tx.SystemTask.Get(ctx, id)
			if e != nil {
				return e
			}
			if meta.CancelRequestedAt == nil {
				continue
			}
			if e = finishTaskState(ctx, tx, row, now, "CANCELLED", "NODE_TASK_CANCELLED_AFTER_LEASE"); e != nil {
				return e
			}
			closed++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return closed, nil
}
