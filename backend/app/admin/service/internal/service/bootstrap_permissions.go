package service

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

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
			return role.init(ctx, mapping)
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

// persistMissingPermissions 保留已有 ID、元信息和手工授权。 / Preserve existing IDs, metadata, and manual grants.
// 同步仅补充发现的资源，不清除自定义授权。 / Discover resources without erasing custom authorization.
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
		if current := existingCodes[item.GetCode()]; current != nil {
			// 将显式声明的新 API 合并到已有权限。 / Merge explicitly declared APIs into the existing permission.
			// 保留用户维护的元信息和授权关系。 / Preserve user-managed metadata and grants.
			ids := uniquePermissionIDs(append(append([]uint32(nil), current.ApiIds...), item.ApiIds...))
			if !slices.Equal(ids, uniquePermissionIDs(append([]uint32(nil), current.ApiIds...))) {
				if err = s.permissionRepo.Update(ctx, &permissionV1.UpdatePermissionRequest{
					Id: current.GetId(), Data: &permissionV1.Permission{ApiIds: ids},
					UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"api_ids"}},
				}); err != nil {
					return err
				}
				current.ApiIds = ids
			}
			continue
		}
		if err = s.permissionRepo.Create(ctx, &permissionV1.CreatePermissionRequest{Data: item}); err != nil {
			return err
		}
	}
	return nil
}

// syncSystemRoutePermissions 只维护已声明的系统权限。 / Maintain only declared system permissions.
// SSE 属于 sys:access_backend，平台管理员沿用全 API 语义。 / SSE uses sys:access_backend; platform admins retain all-API access.
func (s *PermissionService) syncSystemRoutePermissions(ctx context.Context) error {
	if s.routePolicy == nil {
		return adminV1.ErrorInternalServerError("validated route policy registry is missing")
	}
	apis, err := s.apiRepo.List(ctx, &paginationV1.PagingRequest{
		NoPaging: trans.Ptr(true), FilteringType: &paginationV1.PagingRequest_Query{Query: `{"status":"ON"}`},
	})
	if err != nil {
		return err
	}
	bindings := map[string][]uint32{constants.SystemPlatformAdminPermissionCode: {}}
	for _, api := range apis.Items {
		route, registered := s.routePolicy.Lookup(api.GetMethod(), api.GetPath())
		if !registered {
			continue
		}
		bindings[constants.SystemPlatformAdminPermissionCode] = append(bindings[constants.SystemPlatformAdminPermissionCode], api.GetId())
		if !route.Public && strings.HasPrefix(route.Permission, constants.SystemPermissionCodePrefix) {
			bindings[route.Permission] = append(bindings[route.Permission], api.GetId())
		}
	}
	permissions, err := s.permissionRepo.List(ctx, allPermissionsRequest(), nil)
	if err != nil {
		return err
	}
	for _, item := range permissions.Items {
		ids, declared := bindings[item.GetCode()]
		if !declared {
			continue
		}
		if item.GetCode() != constants.SystemPlatformAdminPermissionCode {
			ids = append(ids, item.GetApiIds()...)
		}
		ids = uniquePermissionIDs(ids)
		if err = s.permissionRepo.Update(ctx, &permissionV1.UpdatePermissionRequest{
			Id: item.GetId(), Data: &permissionV1.Permission{ApiIds: ids},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"api_ids"}},
		}); err != nil {
			return err
		}
	}
	return nil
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
