package data

import (
	"context"
	"strings"

	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/data/ent/rolepermission"
	"cdn-go/app/license/service/internal/data/ent/setting"
	"cdn-go/pkg/routepolicy"
)

// M1-07: versioned additive metadata seed; never restore grants removed after the first upgrade.
func (r *AdminRepo) InitializeReleases(ctx context.Context, registry *routepolicy.Registry) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		if err := advisory(ctx, tx, "license:release-seed-v1"); err != nil {
			return err
		}
		exists, err := tx.Setting.Query().Where(setting.KeyEQ("release-seed-v1")).Exist(ctx)
		if err != nil || exists {
			return err
		}
		roles, err := tx.Role.Query().Where(role.CodeIn("super_admin", "cdn_operator", "cdn_finance", "cdn_viewer")).All(ctx)
		if err != nil {
			return err
		}
		codes := map[string]bool{}
		for _, route := range registry.Routes() {
			if strings.HasPrefix(route.Permission, "cdn:license_release:") {
				codes[route.Permission] = true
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
		return tx.Setting.Create().SetKey("release-seed-v1").Exec(ctx)
	})
}
