package data

import (
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/role"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userrole"
	"cdn-go/pkg/constants"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"errors"
)

// InitializeSeedAdminRole performs the approved legacy handoff exactly once. / 不重置密码、不重复授予权限。
func (r *AccountSecurityRepo) InitializeSeedAdminRole(ctx context.Context) (err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	account, err := tx.User.Query().Where(user.UsernameEQ(constants.DefaultAdminUserName), user.TenantIDEQ(0), user.UserTypeEQ("ADMIN")).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if err = ensureAccountSecurity(ctx, tx.Client(), account.ID); err != nil {
		return err
	}
	state, err := tx.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(account.ID))).Only(ctx)
	if err != nil {
		return err
	}
	if state.SeedRoleMigrated {
		return tx.Commit()
	}
	legacy, err := tx.Role.Query().Where(role.CodeEQ(constants.PlatformAdminRoleCode), role.TenantIDEQ(0)).Only(ctx)
	if err != nil {
		return err
	}
	assigned, err := tx.UserRole.Query().Where(userrole.UserIDEQ(account.ID), userrole.RoleIDEQ(legacy.ID)).Exist(ctx)
	if err != nil {
		return err
	}
	if assigned {
		super, err := tx.Role.Query().Where(role.CodeEQ(constants.SuperAdminRoleCode), role.TenantIDEQ(0)).Only(ctx)
		if err != nil {
			return err
		}
		if err = tx.UserRole.CreateBulk(tx.UserRole.Create().SetTenantID(0).SetUserID(account.ID).SetRoleID(super.ID).SetIsPrimary(true)).OnConflictColumns(userrole.FieldTenantID, userrole.FieldUserID, userrole.FieldRoleID).DoNothing().Exec(ctx); err != nil {
			return err
		}
	}
	if _, err = tx.AccountSecurity.UpdateOneID(state.ID).SetSeedRoleMigrated(true).Save(ctx); err != nil {
		return err
	}
	return tx.Commit()
}
