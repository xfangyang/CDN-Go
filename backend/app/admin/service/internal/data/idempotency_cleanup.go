package data

import (
	"context"
	"database/sql"
	"fmt"
)

type idempotencySQL interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// IdempotencyCleaner 分批清理已过期结果，跳过被其它事务锁住的记录。 / Delete expired results in bounded batches, skipping locked rows.
type IdempotencyCleaner struct{ db idempotencySQL }

func NewIdempotencyCleaner(db idempotencySQL) *IdempotencyCleaner { return &IdempotencyCleaner{db: db} }
func (r *IdempotencyCleaner) DeleteExpired(ctx context.Context, limit int) (int64, error) {
	if limit < 1 || limit > 10000 {
		return 0, fmt.Errorf("invalid idempotency cleanup batch size")
	}
	result, err := r.db.ExecContext(ctx, `WITH expired AS (
 SELECT id FROM cdn_idempotency_records WHERE expires_at < now()
 ORDER BY expires_at, id LIMIT $1 FOR UPDATE SKIP LOCKED
 ) DELETE FROM cdn_idempotency_records WHERE id IN (SELECT id FROM expired)`, limit)
	if err != nil {
		return 0, fmt.Errorf("delete expired idempotency records: %w", err)
	}
	return result.RowsAffected()
}
