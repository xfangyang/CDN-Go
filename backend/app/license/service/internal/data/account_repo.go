package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/accountrole"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/data/ent/rolepermission"
	"context"
	"strconv"
)

func (r *AdminRepo) Secrets() biz.SecretStore { return r.data.secrets }
func accountState(a *ent.Account) *biz.SellerAccount {
	out := &biz.SellerAccount{ID: a.ID, Revision: a.Revision, Username: a.Username, PasswordHash: a.PasswordHash, Enabled: a.Enabled, MustChange: a.MustChangePassword, Kind: string(a.Kind)}
	if a.TotpCiphertext != nil {
		out.TOTPCiphertext = *a.TotpCiphertext
	}
	return out
}
func (r *AdminRepo) AccountByName(ctx context.Context, name string) (*biz.SellerAccount, error) {
	a, err := r.data.Client.Account.Query().Where(account.UsernameEQ(name), account.KindEQ(account.KindSELLER)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return accountState(a), nil
}
func (r *AdminRepo) AccountByID(ctx context.Context, id uint64) (*biz.SellerAccount, error) {
	a, err := r.data.Client.Account.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return accountState(a), nil
}
func (r *AdminRepo) CompleteSetup(ctx context.Context, a *biz.SellerAccount, password, cipher string) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		q := tx.Account.Update().Where(account.IDEQ(a.ID), account.RevisionEQ(a.Revision), account.EnabledEQ(true), account.KindEQ(account.KindSELLER)).SetTotpCiphertext(cipher).SetMustChangePassword(false).AddRevision(1)
		if password != "" {
			q.SetPasswordHash(password)
		}
		n, err := q.Save(ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return biz.AdminError("CONFLICT_REVISION")
		}
		return audit(ctx, tx, a.ID, "account:setup", "", 0, 0, map[string]string{"account_id": strconv.FormatUint(a.ID, 10)})
	})
}
func (r *AdminRepo) Permissions(ctx context.Context, id uint64) ([]string, []string, error) {
	ars, err := r.data.Client.AccountRole.Query().Where(accountrole.AccountIDEQ(id)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]uint64, 0, len(ars))
	for _, a := range ars {
		ids = append(ids, a.RoleID)
	}
	roles, err := r.data.Client.Role.Query().Where(role.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	codes := make([]string, 0, len(roles))
	for _, r := range roles {
		codes = append(codes, r.Code)
	}
	links, err := r.data.Client.RolePermission.Query().Where(rolepermission.RoleIDIn(ids...)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	pids := make([]uint64, 0, len(links))
	for _, p := range links {
		pids = append(pids, p.PermissionID)
	}
	perms, err := r.data.Client.Permission.Query().Where(permission.IDIn(pids...)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		out = append(out, p.Code)
	}
	return out, codes, nil
}
