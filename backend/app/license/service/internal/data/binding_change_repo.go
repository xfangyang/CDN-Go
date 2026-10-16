package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/storeaccount"
	"cdn-go/pkg/idempotency"
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

func (r *StoreRepo) WithBindingChange(ctx context.Context, work func(biz.BindingChangeTx) error) (err error) {
	tx, err := r.data.Client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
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
	cache, err := NewIdempotencyRepo(tx)
	if err != nil {
		return err
	}
	if err = work(&bindingChangeTx{tx, cache}); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = tx.Commit()
	done = err == nil
	return err
}

type bindingChangeTx struct {
	tx    *ent.Tx
	cache *IdempotencyRepo
}

func (t *bindingChangeTx) Idempotency() idempotency.Repository { return t.cache }

// R-LIC-07/08: authorize ownership again even for replays; lock license before binding like check/unbind.
// 先锁账号归属，再按校验/解绑同样的顺序锁授权及绑定；不在此执行写入状态限制。
func (t *bindingChangeTx) Load(ctx context.Context, who biz.StoreIdentity, id uint64) (*biz.BindingChangeState, error) {
	if _, err := t.tx.StoreAccount.Query().Where(storeaccount.AccountIDEQ(who.AccountID), storeaccount.CustomerIDEQ(who.CustomerID), storeaccount.EmailVerifiedAtNotNil()).ForShare().Only(ctx); err != nil {
		return nil, readError(err)
	}
	l, err := t.tx.License.Query().Where(license.IDEQ(id), license.CustomerIDEQ(who.CustomerID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	s := &biz.BindingChangeState{License: licenseDTO(l)}
	b, err := t.tx.Binding.Query().Where(binding.LicenseIDEQ(id), binding.ReleasedAtIsNil()).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	s.Binding = &biz.BindingState{ID: b.ID, LicenseID: b.LicenseID, Generation: b.Generation, Deployment: b.DeploymentID, IP: b.BoundIP, CredentialHash: b.CredentialHash}
	if b.PendingIP != nil {
		s.Binding.PendingIP = *b.PendingIP
	}
	if b.MachineCodeHash != nil {
		s.Binding.MachineHash = *b.MachineCodeHash
	}
	if b.CredentialCiphertext != nil {
		s.Binding.Ciphertext = *b.CredentialCiphertext
	}
	return s, nil
}

// R-LIC-07: exact elapsed 30 days releases the old attempt: (now-30d, now], separately per action/license.
// 只统计成功的客户自助审计；绑定释放或销售方动作不重置/消耗该授权的滚动额度。
func (t *bindingChangeTx) Usage(ctx context.Context, id uint64, now time.Time) (uint32, uint32, error) {
	q := t.tx.ChangeLog.Query().Where(changelog.LicenseIDEQ(id), changelog.ActorKindEQ(changelog.ActorKindSTORE), changelog.CreatedAtGT(now.Add(-biz.BindingChangeWindow)), changelog.CreatedAtLTE(now))
	ips, err := q.Clone().Where(changelog.ActionEQ(biz.ChangeIPAction)).Count(ctx)
	if err != nil {
		return 0, 0, err
	}
	machines, err := q.Clone().Where(changelog.ActionEQ(biz.ClearMachineAction)).Count(ctx)
	return uint32(min(ips, int(biz.BindingChangeLimit))), uint32(min(machines, int(biz.BindingChangeLimit))), err
}
func (t *bindingChangeTx) Save(ctx context.Context, who biz.StoreIdentity, s *biz.BindingChangeState, action string, now time.Time) error {
	b, l := s.Binding, s.License
	u := t.tx.Binding.UpdateOneID(b.ID).SetGeneration(b.Generation)
	if b.PendingIP == "" {
		u.ClearPendingIP()
	} else {
		u.SetPendingIP(b.PendingIP)
	}
	if b.MachineHash == "" {
		u.ClearMachineCodeHash()
	} else {
		u.SetMachineCodeHash(b.MachineHash)
	}
	if err := u.Exec(ctx); err != nil {
		return err
	}
	if err := t.tx.License.UpdateOneID(l.Id).SetBindingGeneration(l.BindingGeneration).SetRevision(l.Revision).Exec(ctx); err != nil {
		return err
	}
	return t.tx.ChangeLog.Create().SetLicenseID(l.Id).SetCustomerID(who.CustomerID).SetActorKind(changelog.ActorKindSTORE).SetActorID(who.AccountID).SetAction(action).
		SetDetails(map[string]string{"binding_id": strconv.FormatUint(b.ID, 10), "before_generation": strconv.FormatUint(b.Generation-1, 10), "after_generation": strconv.FormatUint(b.Generation, 10), "target_ip": b.PendingIP}).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
}

var _ biz.BindingChangeRepository = (*StoreRepo)(nil)
