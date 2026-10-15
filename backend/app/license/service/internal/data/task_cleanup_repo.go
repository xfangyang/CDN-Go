package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/checkevent"
	"cdn-go/app/license/service/internal/data/ent/idempotencyrecord"
	"cdn-go/app/license/service/internal/data/ent/order"
	"context"
	entsql "entgo.io/ent/dialect/sql"
	"time"
)

func validBatch(n int) error {
	if n < 1 || n > 1000 {
		return biz.AdminError("INVALID_REQUEST")
	}
	return nil
}
func (r *StoreRepo) TimeoutOrders(ctx context.Context, now time.Time, limit int) (count int, err error) {
	if err = validBatch(limit); err != nil {
		return 0, err
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		rows, err := tx.Order.Query().Where(order.StatusEQ(order.StatusAWAITING_TRANSFER), order.ExpiresAtLTE(now)).Order(order.ByID()).Limit(limit).ForUpdate(entsql.WithLockAction(entsql.SkipLocked)).All(ctx)
		if err != nil {
			return err
		}
		for _, o := range rows {
			if err = tx.Order.UpdateOneID(o.ID).SetStatus(order.StatusCANCELLED).SetReason("payment timeout").Exec(ctx); err != nil {
				return err
			}
			if err = tx.ChangeLog.Create().SetActorKind(changelog.ActorKindSYSTEM).SetAction("order:timeout").SetCustomerID(o.CustomerID).SetReason("payment timeout").SetDetails(map[string]string{"order_id": uintString(o.ID)}).Exec(ctx); err != nil {
				return err
			}
			count++
		}
		return nil
	})
	return count, err
}
func (r *StoreRepo) CleanupCheckEvents(ctx context.Context, before time.Time, limit int) (count int, err error) {
	if err = validBatch(limit); err != nil {
		return 0, err
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		ids, err := tx.CheckEvent.Query().Where(checkevent.CreatedAtLT(before)).Order(checkevent.ByID()).Limit(limit).ForUpdate(entsql.WithLockAction(entsql.SkipLocked)).IDs(ctx)
		if err != nil {
			return err
		}
		count, err = tx.CheckEvent.Delete().Where(checkevent.IDIn(ids...)).Exec(ctx)
		return err
	})
	return count, err
}
func (r *StoreRepo) CleanupIdempotency(ctx context.Context, now time.Time, limit int) (count int, err error) {
	if err = validBatch(limit); err != nil {
		return 0, err
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		ids, err := tx.IdempotencyRecord.Query().Where(idempotencyrecord.ExpiresAtLT(now)).Order(idempotencyrecord.ByID()).Limit(limit).ForUpdate(entsql.WithLockAction(entsql.SkipLocked)).IDs(ctx)
		if err != nil {
			return err
		}
		count, err = tx.IdempotencyRecord.Delete().Where(idempotencyrecord.IDIn(ids...)).Exec(ctx)
		return err
	})
	return count, err
}
