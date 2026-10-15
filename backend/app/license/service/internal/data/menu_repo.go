package data

import (
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/menu"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/permissionmenu"
	"context"
)

func (r *AdminRepo) SyncMenus(ctx context.Context) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		for i, item := range []struct{ code, path, point string }{{"overview", "overview", "overview"}, {"customers", "customers", "customer"}, {"templates", "templates", "template"}, {"licenses", "licenses", "license"}, {"check-events", "check-events", "check_event"}, {"change-logs", "change-logs", "change_log"}, {"permissions", "permissions", "permission"}} {
			row, err := tx.Menu.Query().Where(menu.CodeEQ(item.code)).Only(ctx)
			if ent.IsNotFound(err) {
				row, err = tx.Menu.Create().SetCode(item.code).SetName(item.code).SetPath("/seller/" + item.path).SetComponent("seller/" + item.path + "/index").SetSortOrder(int32(i)).Save(ctx)
			} else if err == nil {
				row, err = row.Update().SetPath("/seller/" + item.path).SetComponent("seller/" + item.path + "/index").SetSortOrder(int32(i)).Save(ctx)
			}
			if err != nil {
				return err
			}
			if _, err = tx.PermissionMenu.Delete().Where(permissionmenu.MenuIDEQ(row.ID)).Exec(ctx); err != nil {
				return err
			}
			for _, code := range []string{"cdn:license_" + item.point + ":read", "sys:platform_admin"} {
				point, err := tx.Permission.Query().Where(permission.CodeEQ(code)).Only(ctx)
				if err != nil {
					return err
				}
				if err = tx.PermissionMenu.Create().SetPermissionID(point.ID).SetMenuID(row.ID).Exec(ctx); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
