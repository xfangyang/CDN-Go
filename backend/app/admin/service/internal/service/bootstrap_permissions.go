package service

import (
	"context"
	"fmt"
	"sort"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/pkg/constants"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/middleware/auth"
)

// BootstrapPermissions 在全部 HTTP 路由校验完成后运行。 / Run after validating the complete HTTP inventory.
// M0-03: 构造过程不得静默播种或加载不完整策略。 / Constructors must not silently seed or load incomplete policies.
func BootstrapPermissions(ctx context.Context, role *RoleService, api *ApiService, permission *PermissionService, menu *MenuService, user *UserService) error {
	if role == nil || api == nil || permission == nil || menu == nil || user == nil || api.routePolicy == nil || permission.routePolicy == nil {
		return adminV1.ErrorInternalServerError("permission bootstrap dependencies are incomplete")
	}
	ctx = auth.NewContext(appViewer.NewSystemViewerContext(ctx), &authenticationV1.UserTokenPayload{
		UserId: 0, TenantId: trans.Ptr(uint32(0)),
	})
	api.afterSync = func(ctx context.Context) error { return permission.syncPermissions(ctx, false) }
	steps := []struct {
		name string
		run  func(context.Context) error
	}{
		{"registered APIs", api.init},
		{"default menus", menu.init},
		{"permissions", permission.init},
		{"default roles", func(ctx context.Context) error {
			mapping, err := permission.defaultPermissionIDs(ctx)
			if err != nil {
				return err
			}
			if err := role.init(ctx, mapping); err != nil {
				return err
			}
			return role.roleRepo.ReconcileBuiltinRolePermissions(ctx, api.routePolicy)
		}},
		{"default account", user.init},
		{"authorization policies", api.authorizer.ResetPolicies},
	}
	for _, step := range steps {
		if err := step.run(ctx); err != nil {
			return fmt.Errorf("initialize %s: %w", step.name, err)
		}
	}
	return nil
}

func allPermissionsRequest() *paginationV1.PagingRequest {
	return &paginationV1.PagingRequest{NoPaging: trans.Ptr(true)}
}

func (s *PermissionService) createDefaultPermissions(ctx context.Context) error {
	groups, err := s.permissionGroupRepo.List(ctx, allPermissionsRequest(), false)
	if err != nil {
		return err
	}
	groupByName := make(map[string]*permissionV1.PermissionGroup)
	for _, group := range groups.Items {
		groupByName[group.GetModule()+"\x00"+group.GetName()] = group
	}
	groupIDs := make(map[uint32]uint32)
	for index, seed := range constants.DefaultPermissionGroups {
		key := seed.GetModule() + "\x00" + seed.GetName()
		group := groupByName[key]
		if group == nil {
			value := proto.Clone(seed).(*permissionV1.PermissionGroup)
			value.Id, value.Path = nil, nil
			if value.GetParentId() != 0 {
				parentID, ok := groupIDs[value.GetParentId()]
				if !ok {
					return adminV1.ErrorInternalServerError("default permission group parent is missing")
				}
				value.ParentId = trans.Ptr(parentID)
			}
			group, err = s.permissionGroupRepo.Create(ctx, &permissionV1.CreatePermissionGroupRequest{Data: value})
			if err != nil {
				return err
			}
			groupByName[key] = group
		}
		groupIDs[uint32(index+1)] = group.GetId()
	}
	permissions, err := s.permissionRepo.List(ctx, allPermissionsRequest(), nil)
	if err != nil {
		return err
	}
	existing := make(map[string]bool)
	for _, item := range permissions.Items {
		existing[item.GetCode()] = true
	}
	for _, seed := range constants.DefaultPermissions {
		if existing[seed.GetCode()] {
			continue
		}
		value := proto.Clone(seed).(*permissionV1.Permission)
		value.Id = nil
		value.GroupId = trans.Ptr(groupIDs[seed.GetGroupId()])
		// API 关联来自登记路由，不能依赖历史数字 ID。 / Registered routes supply bindings instead of historical numeric API IDs.
		value.ApiIds = nil
		if err = s.permissionRepo.Create(ctx, &permissionV1.CreatePermissionRequest{Data: value}); err != nil {
			return err
		}
	}
	return nil
}

func (s *PermissionService) defaultPermissionIDs(ctx context.Context) (map[uint32]uint32, error) {
	items, err := s.permissionRepo.List(ctx, allPermissionsRequest(), nil)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]uint32)
	for _, item := range items.Items {
		byCode[item.GetCode()] = item.GetId()
	}
	result := make(map[uint32]uint32)
	for index, seed := range constants.DefaultPermissions {
		id := byCode[seed.GetCode()]
		if id == 0 {
			return nil, adminV1.ErrorInternalServerError("default permission %s is missing", seed.GetCode())
		}
		result[uint32(index+1)] = id
	}
	return result, nil
}

// persistMissingPermissions 保留已有 ID、元信息及角色分配，接口绑定单独重建。 / Preserve IDs, metadata and role grants; rebuild API bindings separately.
func (s *PermissionService) persistMissingPermissions(ctx context.Context, groups []*permissionV1.PermissionGroup, permissions []*permissionV1.Permission, grouped map[string][]*permissionV1.Permission) error {
	existingGroups, err := s.permissionGroupRepo.List(ctx, allPermissionsRequest(), false)
	if err != nil {
		return err
	}
	byModule := make(map[string]*permissionV1.PermissionGroup)
	for _, item := range existingGroups.Items {
		byModule[item.GetModule()] = item
	}
	for _, group := range groups {
		current := byModule[group.GetModule()]
		if current == nil {
			current, err = s.permissionGroupRepo.Create(ctx, &permissionV1.CreatePermissionGroupRequest{Data: group})
			if err != nil {
				return err
			}
			byModule[group.GetModule()] = current
		}
		for _, item := range grouped[group.GetModule()] {
			item.GroupId = current.Id
		}
	}
	existingPermissions, err := s.permissionRepo.List(ctx, allPermissionsRequest(), nil)
	if err != nil {
		return err
	}
	existingCodes := make(map[string]*permissionV1.Permission)
	for _, item := range existingPermissions.Items {
		existingCodes[item.GetCode()] = item
	}
	byCode := make(map[string]*permissionV1.Permission)
	for _, item := range permissions {
		if current := byCode[item.GetCode()]; current != nil {
			current.ApiIds = uniquePermissionIDs(append(current.ApiIds, item.ApiIds...))
			current.MenuIds = uniquePermissionIDs(append(current.MenuIds, item.MenuIds...))
		} else {
			byCode[item.GetCode()] = item
		}
	}
	permissions = make([]*permissionV1.Permission, 0, len(byCode))
	for _, item := range byCode {
		permissions = append(permissions, item)
	}
	sort.Slice(permissions, func(i, j int) bool { return permissions[i].GetCode() < permissions[j].GetCode() })
	for _, item := range permissions {
		if existingCodes[item.GetCode()] != nil {
			continue
		}
		item.ApiIds = nil

		if err = s.permissionRepo.Create(ctx, &permissionV1.CreatePermissionRequest{Data: item}); err != nil {
			return err
		}
	}
	return nil
}

// syncSystemRoutePermissions 在同一事务内重建完整接口绑定。 / Rebuild every registry-defined API binding atomically.
func (s *PermissionService) syncSystemRoutePermissions(ctx context.Context) error {
	return s.permissionRepo.RebuildRouteBindings(ctx, s.routePolicy)
}

func uniquePermissionIDs(ids []uint32) []uint32 {
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := make([]uint32, 0, len(ids))
	for _, id := range ids {
		if len(result) == 0 || result[len(result)-1] != id {
			result = append(result, id)
		}
	}
	return result
}
