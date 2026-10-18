package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usergroup"
	"context"
)

// Initialize only fills missing auxiliary profiles for earlier admin-created customers. / 不覆盖已有验证、密码或角色。
func (r *CustomerRepo) initializeCustomerProfiles(ctx context.Context, tx *ent.Tx, groupID uint64) error {
	group, err := tx.UserGroup.Get(ctx, groupID)
	if err != nil {
		return err
	}
	count, err := tx.UserGroup.Query().Where(usergroup.IsDefaultEQ(true)).Count(ctx)
	if err != nil {
		return err
	}
	if !group.IsDefault || count != 1 {
		return biz.CustomerError("INVALID_SETTINGS")
	}
	users, err := tx.User.Query().Where(user.TenantIDEQ(0), user.UserTypeEQ("CUSTOMER")).All(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		exists, err := tx.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(u.ID))).Exist(ctx)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		create := tx.CustomerProfile.Create().SetUserID(uint64(u.ID)).SetUserGroupID(groupID)
		if u.Status == nil || *u.Status != user.StatusNormal {
			create.SetStatus(customerprofile.StatusDISABLED)
		}
		if err = create.Exec(ctx); err != nil {
			return err
		}
		if err = ensureAccountSecurity(ctx, tx.Client(), u.ID); err != nil {
			return err
		}
		if err = r.invalidateEmail(ctx, tx, u.ID, valueString(u.Email)); err != nil {
			return err
		}
	}
	return nil
}
