package biz

import (
	"fmt"
	"slices"
	"sort"

	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

var masterRolePermissionClasses = constants.MasterPermissionClasses()

// BuiltinRolePermissions computes only reviewed, actually registered capabilities. / 固定矩阵不授权未来通配接口。
func BuiltinRolePermissions(registry *routepolicy.Registry) (map[string][]string, error) {
	if registry == nil {
		return nil, fmt.Errorf("role policy route registry is required")
	}
	classes := masterRolePermissionClasses
	codes := map[string]bool{constants.SystemPlatformAdminPermissionCode: true, constants.SystemAccessBackendPermissionCode: true}
	for _, route := range registry.Routes() {
		if route.Public {
			continue
		}
		class, ok := classes[route.Permission]
		if !ok {
			return nil, fmt.Errorf("registered permission %q has no reviewed role classification", route.Permission)
		}
		if (route.Portal == routepolicy.PortalUser) != (class == constants.PermissionCustomer) {
			return nil, fmt.Errorf("registered permission %q has inconsistent role portal", route.Permission)
		}
		codes[route.Permission] = true
	}
	result := make(map[string][]string)
	for _, role := range []string{constants.SuperAdminRoleCode, constants.OperatorRoleCode, constants.FinanceRoleCode, constants.ViewerRoleCode, constants.CustomerRoleCode} {
		result[role] = []string{}
		for code := range codes {
			if BuiltinRoleAllows(role, classes[code]) {
				result[role] = append(result[role], code)
			}
		}
		sort.Strings(result[role])
	}
	return result, nil
}

func BuiltinRoleAllows(role string, class constants.PermissionClass) bool {
	if class == "" {
		return false
	}
	switch role {
	case constants.SuperAdminRoleCode:
		return true
	case constants.CustomerRoleCode:
		return class == constants.PermissionCustomer
	case constants.OperatorRoleCode:
		return slices.Contains([]constants.PermissionClass{constants.PermissionSelf, constants.PermissionBusinessRead, constants.PermissionBusinessWrite, constants.PermissionFinanceRead, constants.PermissionFinanceWrite}, class)
	case constants.FinanceRoleCode:
		return slices.Contains([]constants.PermissionClass{constants.PermissionSelf, constants.PermissionFinanceRead, constants.PermissionFinanceWrite, constants.PermissionFinanceApprove}, class)
	case constants.ViewerRoleCode:
		return slices.Contains([]constants.PermissionClass{constants.PermissionSelf, constants.PermissionBusinessRead, constants.PermissionFinanceRead}, class)
	default:
		return false
	}
}

// PermissionAllowedForRole also protects legacy/custom grants without rewriting them. / 保留自定义授权数据，但不能旁路专属系统能力。
func PermissionAllowedForRole(role, code string) bool {
	class := masterRolePermissionClasses[code]
	if constants.IsBuiltinRoleCode(role) {
		return BuiltinRoleAllows(role, class)
	}
	if role == constants.PlatformAdminRoleCode || constants.IsTemplateRoleCode(role) || constants.IsReservedRoleCode(role) {
		return false
	}
	return class != constants.PermissionSystem && class != constants.PermissionCustomer
}

func CheckRoleCreation(code string) error {
	if code == "" || constants.IsBuiltinRoleCode(code) || code == constants.PlatformAdminRoleCode || constants.IsTemplateRoleCode(code) || constants.IsReservedRoleCode(code) {
		return permissionV1.ErrorForbidden("reserved role code")
	}
	return nil
}

// CheckRoleUpdate rejects, rather than silently removing, protected policy fields. / U-027 固定权限集合后端拒绝编辑。
func CheckRoleUpdate(current *permissionV1.Role, req *permissionV1.UpdateRoleRequest) error {
	if current == nil || req == nil || req.Data == nil {
		return permissionV1.ErrorBadRequest("invalid role update")
	}
	if current.GetCode() == constants.PlatformAdminRoleCode || constants.IsTemplateRoleCode(current.GetCode()) {
		return permissionV1.ErrorForbidden("internal compatibility roles are read-only")
	}
	if !constants.IsBuiltinRoleCode(current.GetCode()) {
		if req.Data.Code != nil && req.Data.GetCode() != current.GetCode() {
			return CheckRoleCreation(req.Data.GetCode())
		}
		return nil
	}
	for _, path := range req.GetUpdateMask().GetPaths() {
		if !slices.Contains([]string{"name", "description", "sort_order", "sortOrder", "id", "updated_by", "updatedBy"}, path) {
			return permissionV1.ErrorForbidden("built-in role policy is read-only")
		}
	}
	if req.Data.Permissions != nil || req.Data.Code != nil || req.Data.Status != nil || req.Data.Type != nil || req.Data.IsProtected != nil || req.Data.DataScope != nil || req.Data.FieldPermissions != nil || req.Data.OrgUnits != nil || req.Data.TenantId != nil {
		return permissionV1.ErrorForbidden("built-in role policy is read-only")
	}
	return nil
}

// PrepareSelfProfileUpdate blocks role/status/type injection through the GoWind profile DTO. / 本人资料不能承担管理员账号管理。
func PrepareSelfProfileUpdate(req *identityV1.UpdateUserRequest) error {
	if req == nil || req.Data == nil {
		return identityV1.ErrorBadRequest("invalid profile update")
	}
	if req.GetAllowMissing() || req.GetPassword() != "" {
		return identityV1.ErrorForbidden("profile cannot change account policy")
	}
	if req.Data.RoleIds != nil || req.Data.Roles != nil || req.Data.OrgUnitIds != nil || req.Data.PositionIds != nil {
		return identityV1.ErrorForbidden("profile cannot change account roles or organization")
	}
	allowed := []string{"id", "nickname", "realname", "email", "mobile", "telephone", "gender", "region", "address", "description"}
	for _, path := range req.GetUpdateMask().GetPaths() {
		if !slices.Contains(allowed, path) {
			return identityV1.ErrorForbidden("profile field %s is not editable", path)
		}
	}
	var invalid string
	paths := []string{}
	req.Data.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		name := string(field.Name())
		if !slices.Contains(allowed, name) {
			invalid = name
			return false
		}
		paths = append(paths, name)
		return true
	})
	if invalid != "" {
		return identityV1.ErrorForbidden("profile field %s is not editable", invalid)
	}
	if len(req.GetUpdateMask().GetPaths()) == 0 {
		if len(paths) == 0 {
			return identityV1.ErrorBadRequest("no editable profile fields")
		}
		req.UpdateMask = &fieldmaskpb.FieldMask{Paths: paths}
	}
	return nil
}
