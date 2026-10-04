package data

import (
	"cdn-go/pkg/routepolicy"
	"context"
	"errors"
	"fmt"
)

// RebuildRouteBindings 只读登记表决定权限接口关系，删除其它关联。 / Replace all API bindings using the registry as the sole authority.
func (r *PermissionRepo) RebuildRouteBindings(ctx context.Context, registry *routepolicy.Registry) (err error) {
	if registry == nil {
		return fmt.Errorf("route registry is required")
	}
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
	byCode := make(map[string]uint32, len(permissions))
	for _, item := range permissions {
		if item.Code != nil {
			byCode[*item.Code] = item.ID
		}
	}
	apis, err := tx.Api.Query().All(ctx)
	if err != nil {
		return err
	}
	if _, err = tx.PermissionApi.Delete().Exec(ctx); err != nil {
		return err
	}
	for _, item := range apis {
		if item.Method == nil || item.Path == nil {
			continue
		}
		route, ok := registry.Lookup(*item.Method, *item.Path)
		if !ok {
			continue
		}
		for _, code := range route.PermissionCodes() {
			id, ok := byCode[code]
			if !ok {
				continue
			}
			if err = tx.PermissionApi.Create().SetPermissionID(id).SetAPIID(item.ID).Exec(ctx); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
