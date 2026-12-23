package data

import (
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/data/ent/rolepermission"
	"cdn-go/app/license/service/internal/data/ent/setting"
	"cdn-go/pkg/routepolicy"
	"context"
	"strings"
)

const storeCustomerRole = "license_customer"

func defaultGrant(code, point string) bool {
	if code == "super_admin" {
		return true
	}
	if point == "cdn:license_store:access" {
		return code == storeCustomerRole
	}
	if !strings.HasPrefix(point, "cdn:") {
		return false
	}
	switch code {
	case "cdn_operator":
		return !strings.Contains(point, "_permission:") && !strings.Contains(point, "_store_setting:") && point != "cdn:license_order:review"
	case "cdn_viewer":
		return strings.HasSuffix(point, ":read") || strings.HasSuffix(point, ":session")
	case "cdn_finance":
		return strings.HasPrefix(point, "cdn:license_account:") || point == "cdn:license_overview:read" || strings.HasPrefix(point, "cdn:license_order:") || strings.HasPrefix(point, "cdn:license_payment_wallet:")
	}
	return false
}

// Versioned Go seed adds M1-05 metadata once without restoring removed grants or resetting accounts.
// 版本化 Go 播种仅补本任务权限；标记存在后不重新授予被撤销的权限。
func (r *AdminRepo) InitializeStore(ctx context.Context, registry *routepolicy.Registry) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		if err := advisory(ctx, tx, "license:store-seed-v1"); err != nil {
			return err
		}
		exists, err := tx.Setting.Query().Where(setting.KeyEQ("store-seed-v1")).Exist(ctx)
		if err != nil || exists {
			return err
		}
		buyer, err := tx.Role.Query().Where(role.CodeEQ(storeCustomerRole)).Only(ctx)
		if ent.IsNotFound(err) {
			buyer, err = tx.Role.Create().SetCode(storeCustomerRole).SetName(storeCustomerRole).Save(ctx)
		}
		if err != nil {
			return err
		}
		roles, err := tx.Role.Query().Where(role.CodeIn("super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", buyer.Code)).All(ctx)
		if err != nil {
			return err
		}
		codes := map[string]bool{}
		for _, route := range registry.Routes() {
			if strings.HasPrefix(route.Path, "/license/store/") || strings.Contains(route.Path, "/store-") || strings.Contains(route.Path, "/payment-wallets") || strings.Contains(route.Path, "/orders") {
				if route.Permission != "" {
					codes[route.Permission] = true
				}
			}
		}
		for code := range codes {
			p, err := tx.Permission.Query().Where(permission.CodeEQ(code)).Only(ctx)
			if ent.IsNotFound(err) {
				p, err = tx.Permission.Create().SetCode(code).SetName(code).Save(ctx)
			}
			if err != nil {
				return err
			}
			for _, role := range roles {
				if defaultGrant(role.Code, code) {
					exists, err := tx.RolePermission.Query().Where(rolepermission.RoleIDEQ(role.ID), rolepermission.PermissionIDEQ(p.ID)).Exist(ctx)
					if err != nil {
						return err
					}
					if !exists {
						if err = tx.RolePermission.Create().SetRoleID(role.ID).SetPermissionID(p.ID).Exec(ctx); err != nil {
							return err
						}
					}
				}
			}
		}
		return tx.Setting.Create().SetKey("store-seed-v1").Exec(ctx)
	})
}

// InitializeActivation adds the permission for issuing activation codes to an
// existing installation, once; grants removed later stay removed.
// 版本化补种“发放激活码”权限点。
func (r *AdminRepo) InitializeActivation(ctx context.Context, registry *routepolicy.Registry) error {
	const point = "cdn:license_license:activation_code"
	return r.transaction(ctx, func(tx *ent.Tx) error {
		if err := advisory(ctx, tx, "license:activation-seed-v1"); err != nil {
			return err
		}
		exists, err := tx.Setting.Query().Where(setting.KeyEQ("activation-seed-v1")).Exist(ctx)
		if err != nil || exists {
			return err
		}
		registered := false
		for _, route := range registry.Routes() {
			registered = registered || route.Permission == point
		}
		if !registered {
			return nil
		}
		p, err := tx.Permission.Query().Where(permission.CodeEQ(point)).Only(ctx)
		if ent.IsNotFound(err) {
			p, err = tx.Permission.Create().SetCode(point).SetName(point).Save(ctx)
		}
		if err != nil {
			return err
		}
		roles, err := tx.Role.Query().Where(role.CodeIn("super_admin", "cdn_operator", "cdn_finance", "cdn_viewer")).All(ctx)
		if err != nil {
			return err
		}
		for _, granted := range roles {
			if !defaultGrant(granted.Code, point) {
				continue
			}
			has, err := tx.RolePermission.Query().Where(rolepermission.RoleIDEQ(granted.ID), rolepermission.PermissionIDEQ(p.ID)).Exist(ctx)
			if err != nil {
				return err
			}
			if !has {
				if err = tx.RolePermission.Create().SetRoleID(granted.ID).SetPermissionID(p.ID).Exec(ctx); err != nil {
					return err
				}
			}
		}
		return tx.Setting.Create().SetKey("activation-seed-v1").Exec(ctx)
	})
}
