package data

import (
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/menu"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/permissionmenu"
	"cdn-go/app/license/service/internal/data/ent/setting"
	"context"
)

func (r *AdminRepo) SyncMenus(ctx context.Context) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		storeEnabled, err := tx.Setting.Query().Where(setting.KeyEQ("store-seed-v1")).Exist(ctx)
		if err != nil {
			return err
		}
		for i, item := range []struct{ code, path, point string }{{"overview", "overview", "overview"}, {"customers", "customers", "customer"}, {"templates", "templates", "template"}, {"licenses", "licenses", "license"}, {"check-events", "check-events", "check_event"}, {"change-logs", "change-logs", "change_log"}, {"permissions", "permissions", "permission"}, {"store-settings", "store-settings", "store_setting"}, {"payment-wallets", "payment-wallets", "payment_wallet"}, {"store-packages", "store-packages", "store_package"}, {"store-accounts", "store-accounts", "store_account"}, {"orders", "orders", "order"}, {"releases", "releases", "release"}} {
			if i >= 7 && !storeEnabled {
				continue
			}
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
