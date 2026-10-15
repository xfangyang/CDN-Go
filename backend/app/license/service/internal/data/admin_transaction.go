package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"context"
	"errors"
)

// adminTransaction keeps audit and writes atomic. / 审计失败与业务一起回滚。
func (r *AdminRepo) transaction(ctx context.Context, work func(*ent.Tx) error) (err error) {
	tx, err := r.data.Client.Tx(ctx)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			err = errors.Join(err, tx.Rollback())
		}
		if ent.IsConstraintError(err) {
			err = biz.AdminError("RESOURCE_CONFLICT")
		}
	}()
	if err = work(tx); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = tx.Commit()
	done = err == nil
	return err
}
