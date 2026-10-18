package data

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/permission"
	"cdn-go/app/admin/service/internal/data/ent/role"
	"cdn-go/app/admin/service/internal/data/ent/rolepermission"
	"cdn-go/app/admin/service/internal/data/ent/userrole"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"
)

// ReconcileBuiltinRolePermissions changes only the five fixed role policies. / U-027 不触碰账号分配、自定义角色及既有资源 ID。
func (r *RoleRepo) ReconcileBuiltinRolePermissions(ctx context.Context, registry *routepolicy.Registry) (err error) {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	permissions, err := tx.Permission.Query().All(ctx)
	if err != nil {
		return err
	}
	byCode := make(map[string]uint32)
	for _, item := range permissions {
		if item.Code != nil {
			byCode[*item.Code] = item.ID
		}
	}
	roles, err := tx.Role.Query().Where(role.TenantIDEQ(0)).All(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(roles, func(item *ent.Role) bool { return item.Code != nil && constants.IsBuiltinRoleCode(*item.Code) }) {
		return tx.Commit()
	}
	matrix, err := biz.BuiltinRolePermissions(registry)
	if err != nil {
		return err
	}
	for _, item := range roles {
		if item.Code == nil {
			continue
		}
		codes, builtin := matrix[*item.Code]
		if !builtin {
			continue
		}
		ids := make([]uint32, 0, len(codes))
		for _, code := range codes {
			id, exists := byCode[code]
			if !exists {
				return fmt.Errorf("built-in role %q requires missing permission %q", *item.Code, code)
			}
			ids = append(ids, id)
		}
		links, err := tx.RolePermission.Query().Where(rolepermission.RoleIDEQ(item.ID)).All(ctx)
		if err != nil {
			return err
		}
		existing := make(map[uint32]bool)
		changed := false
		for _, link := range links {
			if link.PermissionID == nil || !slices.Contains(ids, *link.PermissionID) {
				if err := tx.RolePermission.DeleteOneID(link.ID).Exec(ctx); err != nil {
					return err
				}
				changed = true
				continue
			}
			existing[*link.PermissionID] = true
			if link.Status == nil || *link.Status != rolepermission.StatusOn || link.Effect == nil || *link.Effect != rolepermission.EffectAllow {
				if err := tx.RolePermission.UpdateOneID(link.ID).SetStatus(rolepermission.StatusOn).SetEffect(rolepermission.EffectAllow).Exec(ctx); err != nil {
					return err
				}
				changed = true
			}
		}
		for _, id := range ids {
			if !existing[id] {
				if err := tx.RolePermission.Create().SetTenantID(0).SetRoleID(item.ID).SetPermissionID(id).SetStatus(rolepermission.StatusOn).SetEffect(rolepermission.EffectAllow).Exec(ctx); err != nil {
					return err
				}
				changed = true
			}
		}
		if changed {
			if err := invalidateRoleSessions(ctx, tx, item.ID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Role policy changes revoke old access/refresh proofs within the same transaction. / 权限变化原子撤销旧证明。
func invalidateRoleSessions(ctx context.Context, tx *ent.Tx, roleID uint32) error {
	ids, err := tx.UserRole.Query().Where(userrole.RoleIDEQ(roleID)).Select(userrole.FieldUserID).Ints(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	userIDs := make([]uint64, len(ids))
	for i, id := range ids {
		userIDs[i] = uint64(id)
	}
	_, err = tx.AccountSecurity.Update().Where(accountsecurity.UserIDIn(userIDs...)).AddVersion(1).Save(ctx)
	return err
}

// EffectivePermissionCodes is shared by sign-in and frontend access codes. / 与 Casbin 采用同一专属能力边界。
func (r *RoleRepo) EffectivePermissionCodes(ctx context.Context, roleIDs []uint32) ([]string, error) {
	roles, err := r.entClient.Client().Role.Query().Where(role.IDIn(roleIDs...), role.StatusEQ(role.StatusOn)).All(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]bool)
	for _, item := range roles {
		if item.Code == nil {
			continue
		}
		ids, err := r.entClient.Client().RolePermission.Query().Where(rolepermission.RoleIDEQ(item.ID), rolepermission.StatusEQ(rolepermission.StatusOn), rolepermission.EffectEQ(rolepermission.EffectAllow)).Select(rolepermission.FieldPermissionID).Ints(ctx)
		if err != nil {
			return nil, err
		}
		permissionIDs := make([]uint32, len(ids))
		for i, id := range ids {
			permissionIDs[i] = uint32(id)
		}
		codes, err := r.entClient.Client().Permission.Query().Where(permission.IDIn(permissionIDs...), permission.StatusEQ(permission.StatusOn)).Select(permission.FieldCode).Strings(ctx)
		if err != nil {
			return nil, err
		}
		for _, code := range codes {
			if biz.PermissionAllowedForRole(*item.Code, code) {
				result[code] = true
			}
		}
	}
	codes := make([]string, 0, len(result))
	for code := range result {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes, nil
}

func (r *RoleRepo) checkCustomRolePermissions(ctx context.Context, code string, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	codes, err := r.entClient.Client().Permission.Query().Where(permission.IDIn(ids...)).Select(permission.FieldCode).Strings(ctx)
	if err != nil {
		return err
	}
	for _, permissionCode := range codes {
		if !biz.PermissionAllowedForRole(code, permissionCode) {
			return permissionV1.ErrorForbidden("permission %s is reserved for its system role", permissionCode)
		}
	}
	return nil
}
