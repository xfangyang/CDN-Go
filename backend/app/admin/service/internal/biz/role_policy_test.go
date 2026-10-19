package biz

import (
	"testing"

	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestM203RolePolicyExplicitMatrix_R_AUTH_09(t *testing.T) {
	for _, row := range []struct {
		class constants.PermissionClass
		roles []string
	}{
		{constants.PermissionSelf, []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer"}},
		{constants.PermissionBusinessRead, []string{"super_admin", "cdn_operator", "cdn_viewer"}},
		{constants.PermissionBusinessWrite, []string{"super_admin", "cdn_operator"}},
		{constants.PermissionSystem, []string{"super_admin"}},
		{constants.PermissionCustomer, []string{"super_admin", "cdn_customer"}},
		{constants.PermissionFinanceRead, []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer"}},
		{constants.PermissionFinanceWrite, []string{"super_admin", "cdn_operator", "cdn_finance"}},
		{constants.PermissionFinanceApprove, []string{"super_admin", "cdn_finance"}},
	} {
		for _, role := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer", "custom"} {
			t.Run(string(row.class)+"/"+role, func(t *testing.T) {
				require.Equal(t, slicesContains(row.roles, role), BuiltinRoleAllows(role, row.class))
			})
		}
	}
	require.False(t, BuiltinRoleAllows("super_admin", ""))
	for _, role := range []string{"cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer", "custom", "platform:admin", "sys:machine", "template:tenant:manager"} {
		require.False(t, PermissionAllowedForRole(role, "role:edit"), role)
		require.False(t, PermissionAllowedForRole(role, "sys:platform_admin"), role)
	}
	require.True(t, PermissionAllowedForRole("custom", "cdn:customer:manage"))
	require.True(t, PermissionAllowedForRole("custom", "test-only:custom"))
	require.False(t, PermissionAllowedForRole("custom", "cdn:account:view"))
}

func slicesContains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func TestM203RolePolicyRequiresReviewedRoutes_R_AUTH_06(t *testing.T) {
	_, err := BuiltinRolePermissions(nil)
	require.Error(t, err)
	for _, row := range []struct {
		code   string
		portal routepolicy.Portal
	}{
		{"cdn:future:write", routepolicy.PortalAdmin},
		{"cdn:account:view", routepolicy.PortalAdmin},
		{"user:view", routepolicy.PortalUser},
	} {
		registry, err := routepolicy.New([]routepolicy.Route{{Method: "GET", Path: "/test-only", Operation: "test/Read", Permission: row.code, Portal: row.portal, License: routepolicy.LicenseRead}})
		require.NoError(t, err)
		_, err = BuiltinRolePermissions(registry)
		require.Error(t, err)
	}
	registry, err := routepolicy.New([]routepolicy.Route{{Method: "GET", Path: "/test-only", Operation: "test/Read", Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead}})
	require.NoError(t, err)
	matrix, err := BuiltinRolePermissions(registry)
	require.NoError(t, err)
	require.Equal(t, []string{"cdn:customer:view", "sys:access_backend"}, matrix["cdn_operator"])
	require.Equal(t, []string{"sys:access_backend"}, matrix["cdn_finance"])
	require.Empty(t, matrix["cdn_customer"])
}

func TestM203BuiltinRoleEditRejected_U027(t *testing.T) {
	for _, role := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer"} {
		current := &permissionV1.Role{Code: trans.Ptr(role)}
		for _, request := range []*permissionV1.UpdateRoleRequest{
			{Data: &permissionV1.Role{Permissions: []uint32{1}}},
			{Data: &permissionV1.Role{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"permissions"}}},
			{Data: &permissionV1.Role{Code: trans.Ptr(role)}},
			{Data: &permissionV1.Role{Status: permissionV1.Role_OFF.Enum()}},
			{Data: &permissionV1.Role{IsProtected: trans.Ptr(false)}},
			{Data: &permissionV1.Role{TenantId: trans.Ptr(uint32(0))}},
			{Data: &permissionV1.Role{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"field_permissions"}}},
		} {
			require.Error(t, CheckRoleUpdate(current, request), role)
		}
		require.NoError(t, CheckRoleUpdate(current, &permissionV1.UpdateRoleRequest{Data: &permissionV1.Role{Name: trans.Ptr("test-only-label"), Description: trans.Ptr("test-only"), SortOrder: trans.Ptr(uint32(4))}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "description", "sort_order"}}}))
		require.Error(t, CheckRoleCreation(role))
	}
	for _, code := range []string{"", "sys:machine", "platform:admin", "template:tenant:manager"} {
		require.Error(t, CheckRoleCreation(code))
	}
	require.NoError(t, CheckRoleCreation("test-only-custom"))
	require.Error(t, CheckRoleUpdate(nil, nil))
	require.Error(t, CheckRoleUpdate(&permissionV1.Role{Code: trans.Ptr("platform:admin")}, &permissionV1.UpdateRoleRequest{Data: &permissionV1.Role{}}))
	require.Error(t, CheckRoleUpdate(&permissionV1.Role{Code: trans.Ptr("custom")}, &permissionV1.UpdateRoleRequest{Data: &permissionV1.Role{Code: trans.Ptr("cdn_viewer")}}))
	require.NoError(t, CheckRoleUpdate(&permissionV1.Role{Code: trans.Ptr("custom")}, &permissionV1.UpdateRoleRequest{Data: &permissionV1.Role{Code: trans.Ptr("custom-2"), Permissions: []uint32{42}}}))
}

func TestM203SelfProfileCannotElevate_R_AUTH_09(t *testing.T) {
	require.Error(t, PrepareSelfProfileUpdate(nil))
	require.Error(t, PrepareSelfProfileUpdate(&identityV1.UpdateUserRequest{Data: &identityV1.User{}}))
	for _, data := range []*identityV1.User{
		{RoleIds: []uint32{1}}, {RoleId: trans.Ptr(uint32(1))}, {UserType: trans.Ptr("ADMIN")},
		{Status: identityV1.User_NORMAL.Enum()}, {TenantId: trans.Ptr(uint32(0))},
		{Roles: []string{"super_admin"}},
	} {
		require.Error(t, PrepareSelfProfileUpdate(&identityV1.UpdateUserRequest{Data: data}))
		require.Error(t, PrepareSelfProfileUpdate(&identityV1.UpdateUserRequest{Data: data, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"nickname"}}}))
	}
	require.Error(t, PrepareSelfProfileUpdate(&identityV1.UpdateUserRequest{Data: &identityV1.User{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"role_ids"}}}))
	require.Error(t, PrepareSelfProfileUpdate(&identityV1.UpdateUserRequest{Data: &identityV1.User{}, AllowMissing: trans.Ptr(true)}))
	require.Error(t, PrepareSelfProfileUpdate(&identityV1.UpdateUserRequest{Data: &identityV1.User{}, Password: trans.Ptr("test-only-not-a-credential")}))
	req := &identityV1.UpdateUserRequest{Data: &identityV1.User{Nickname: trans.Ptr("test-only-name")}}
	require.NoError(t, PrepareSelfProfileUpdate(req))
	require.Equal(t, []string{"nickname"}, req.UpdateMask.Paths)
}
