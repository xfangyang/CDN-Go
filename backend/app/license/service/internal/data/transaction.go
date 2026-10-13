package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/idempotency"
)

type transactionRepositories struct {
	idempotency *IdempotencyRepo
	secrets     *SecretStore
}

func (r *transactionRepositories) Idempotency() idempotency.Repository { return r.idempotency }
func (r *transactionRepositories) Secrets() biz.SecretStore            { return r.secrets }

var _ biz.UnitOfWork = (*Data)(nil)

// WithinTransaction 保证业务结果与幂等结果共同提交，异常与取消均回滚。 / Business and idempotency results commit together; errors, cancellation and panics roll back.
func (d *Data) WithinTransaction(ctx context.Context, work func(biz.TransactionRepositories) error) (err error) {
	if work == nil {
		return fmt.Errorf("transaction callback is required")
	}
	tx, err := d.Client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	repo, err := NewIdempotencyRepo(tx)
	if err != nil {
		return err
	}
	if err = work(&transactionRepositories{idempotency: repo, secrets: d.secrets}); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = tx.Commit()
	done = err == nil
	return err
}
