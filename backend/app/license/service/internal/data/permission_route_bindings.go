package data

import (
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/api"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/permissionapi"
	"cdn-go/app/license/service/internal/data/ent/rolepermission"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/routepolicy"
	"context"
	"fmt"
	"github.com/getkin/kin-openapi/openapi3"
)

// SyncBindings rebuilds from the registry only, never retains manual links. / 登记表唯一来源，缺权限即失败。
func (r *AdminRepo) SyncBindings(ctx context.Context, registry *routepolicy.Registry, openapi []byte) error {
	doc, err := openapi3.NewLoader().LoadFromData(openapi)
	if err != nil {
		return err
	}
	return r.transaction(ctx, func(tx *ent.Tx) error {
		if _, err := tx.PermissionAPI.Delete().Exec(ctx); err != nil {
			return err
		}
		for _, route := range registry.Routes() {
			if route.Operation == "" {
				continue
			}
			item := doc.Paths.Find(route.Path)
			if item == nil {
				return fmt.Errorf("registered API missing from OpenAPI: %s", route.Path)
			}
			operation := item.GetOperation(route.Method)
			if operation == nil {
				return fmt.Errorf("registered method missing from OpenAPI: %s", route.Path)
			}
			row, err := tx.API.Query().Where(api.MethodEQ(route.Method), api.PathEQ(route.Path)).Only(ctx)
			if ent.IsNotFound(err) {
				row, err = tx.API.Create().SetMethod(route.Method).SetPath(route.Path).SetOperation(route.Operation).SetPortal(api.Portal(route.Portal)).SetPublic(route.Public).Save(ctx)
			} else if err == nil {
				row, err = row.Update().SetOperation(route.Operation).SetPortal(api.Portal(route.Portal)).SetPublic(route.Public).Save(ctx)
			}
			if err != nil {
				return err
			}
			for _, code := range route.PermissionCodes() {
				point, err := tx.Permission.Query().Where(permission.CodeEQ(code)).Only(ctx)
				if err != nil {
					return fmt.Errorf("registered permission is missing: %s: %w", code, err)
				}
				if err = tx.PermissionAPI.Create().SetPermissionID(point.ID).SetAPIID(row.ID).Exec(ctx); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
func (r *AdminRepo) ProvideModels(string) authorizer.ModelDataMap { return nil }
func (r *AdminRepo) ProvidePolicies(ctx context.Context) (authorizer.PermissionDataMap, error) {
	result := authorizer.PermissionDataMap{}
	roles, err := r.data.Client.Role.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	for _, role := range roles {
		links, err := r.data.Client.RolePermission.Query().Where(rolepermission.RoleIDEQ(role.ID)).All(ctx)
		if err != nil {
			return nil, err
		}
		var ids []uint64
		for _, link := range links {
			ids = append(ids, link.PermissionID)
		}
		bindings, err := r.data.Client.PermissionAPI.Query().Where(permissionapi.PermissionIDIn(ids...)).All(ctx)
		if err != nil {
			return nil, err
		}
		apiIDs := make([]uint64, 0, len(bindings))
		for _, b := range bindings {
			apiIDs = append(apiIDs, b.APIID)
		}
		apis, err := r.data.Client.API.Query().Where(api.IDIn(apiIDs...), api.PublicEQ(false)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range apis {
			result[role.Code] = append(result[role.Code], authorizer.PermissionData{Path: a.Path, Method: a.Method, Domain: "license"})
		}
	}
	return result, nil
}
