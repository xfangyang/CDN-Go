package service

import (
	"context"
	"encoding/json"
	"testing"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/permission"
	"cdn-go/app/admin/service/internal/data/ent/role"
	"cdn-go/app/admin/service/internal/data/ent/userrole"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func m203Registry(t *testing.T) *routepolicy.Registry {
	t.Helper()
	r, err := routepolicy.New([]routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/me", Operation: "test/Me", Permission: "me:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/me/password", Operation: "test/Password", Permission: "me:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/customers", Operation: "test/Customers", Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/customers", Operation: "test/CreateCustomer", Permission: "cdn:customer:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/roles", Operation: "test/Roles", Permission: "role:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/me", Operation: "test/CustomerMe", Permission: "cdn:account:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	return r
}

// U-027: exercise both production entry points, preserving IDs, custom grants and removed account assignments.
func TestM203BootstrapAndSyncCalibrateWithoutReset_U027(t *testing.T) {
	e := newBootstrapTestEnv(t, m203Registry(t))
	require.NoError(t, e.run(context.Background()))
	baseCtx := e.ctx
	opCtx := auth.NewContext(baseCtx, &authenticationV1.UserTokenPayload{UserId: 1, Roles: []string{constants.SuperAdminRoleCode}})
	viewer, err := e.client.Role.Query().Where(role.CodeEQ(constants.ViewerRoleCode)).Only(baseCtx)
	require.NoError(t, err)
	view, err := e.client.Permission.Query().Where(permission.CodeEQ("cdn:customer:view")).Only(baseCtx)
	require.NoError(t, err)
	write, err := e.client.Permission.Query().Where(permission.CodeEQ("cdn:customer:manage")).Only(baseCtx)
	require.NoError(t, err)
	require.NoError(t, e.role.roleRepo.Create(baseCtx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{Code: trans.Ptr("test-only-custom"), Name: trans.Ptr("custom"), Type: permissionV1.Role_SYSTEM.Enum(), Status: permissionV1.Role_ON.Enum(), Permissions: []uint32{write.ID}}}))
	custom, err := e.client.Role.Query().Where(role.CodeEQ("test-only-custom")).Only(baseCtx)
	require.NoError(t, err)
	// Simulate the owner replacing the seed administrator's role; bootstrap must not undo it.
	_, err = e.client.UserRole.Delete().Where(userrole.UserIDEQ(1)).Exec(baseCtx)
	require.NoError(t, err)
	require.NoError(t, e.client.UserRole.Create().SetTenantID(0).SetUserID(1).SetRoleID(custom.ID).Exec(baseCtx))
	accountRolesBefore, err := e.client.UserRole.Query().All(baseCtx)
	require.NoError(t, err)
	permissionBefore, err := e.client.Permission.Query().All(baseCtx)
	require.NoError(t, err)
	rolesBefore, err := e.client.Role.Query().All(baseCtx)
	require.NoError(t, err)

	for _, run := range []struct {
		name string
		run  func() error
	}{
		{"startup", func() error { return e.run(context.Background()) }},
		{"API sync", func() error { _, err := e.api.SyncApis(opCtx, &emptypb.Empty{}); return err }},
		{"permission sync", func() error { _, err := e.permission.SyncPermissions(opCtx, &emptypb.Empty{}); return err }},
	} {
		t.Run(run.name, func(t *testing.T) {
			// A preexisting invalid grant cannot authorize a viewer even before calibration.
			require.NoError(t, e.client.RolePermission.Create().SetTenantID(0).SetRoleID(viewer.ID).SetPermissionID(write.ID).Exec(baseCtx))
			require.NoError(t, e.role.authorizer.ResetPolicies(baseCtx))
			allowed, err := e.role.authorizer.Engine().IsAuthorized(baseCtx, constants.ViewerRoleCode, "POST", "/api/admin/v1/customers", "0")
			require.NoError(t, err)
			require.False(t, allowed)
			require.NoError(t, run.run())
			current, err := e.role.roleRepo.Get(baseCtx, &permissionV1.GetRoleRequest{QueryBy: &permissionV1.GetRoleRequest_Id{Id: viewer.ID}})
			require.NoError(t, err)
			require.Contains(t, current.Permissions, view.ID)
			require.NotContains(t, current.Permissions, write.ID)
			customAfter, err := e.role.roleRepo.Get(baseCtx, &permissionV1.GetRoleRequest{QueryBy: &permissionV1.GetRoleRequest_Id{Id: custom.ID}})
			require.NoError(t, err)
			require.Equal(t, []uint32{write.ID}, customAfter.Permissions)
			after, err := e.client.UserRole.Query().All(baseCtx)
			require.NoError(t, err)
			beforeJSON, err := json.Marshal(accountRolesBefore)
			require.NoError(t, err)
			afterJSON, err := json.Marshal(after)
			require.NoError(t, err)
			require.JSONEq(t, string(beforeJSON), string(afterJSON), "compare all stored fields, excluding Ent driver/hook state")
			for _, old := range permissionBefore {
				after, err := e.client.Permission.Get(baseCtx, old.ID)
				require.NoError(t, err)
				require.Equal(t, old.Code, after.Code)
			}
			for _, old := range rolesBefore {
				after, err := e.client.Role.Get(baseCtx, old.ID)
				require.NoError(t, err)
				require.Equal(t, old.Code, after.Code)
			}
		})
	}
	// All five built-in roles reject permission updates, including explicit clearing.
	for _, code := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer"} {
		row, err := e.client.Role.Query().Where(role.CodeEQ(code)).Only(baseCtx)
		require.NoError(t, err)
		for _, ids := range [][]uint32{{write.ID}, {}} {
			_, err := e.role.Update(opCtx, &permissionV1.UpdateRoleRequest{Id: row.ID, Data: &permissionV1.Role{Permissions: ids}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"permissions"}}})
			require.Error(t, err, code)
		}
		_, err = e.role.Update(opCtx, &permissionV1.UpdateRoleRequest{Id: row.ID, Data: &permissionV1.Role{Description: trans.Ptr("test-only-updated-description")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"description"}}})
		require.NoError(t, err, code)
	}
}

func TestM203FourAdminRoleCapabilities_R_AUTH_09(t *testing.T) {
	e := newBootstrapTestEnv(t, m203Registry(t))
	require.NoError(t, e.run(context.Background()))
	for _, test := range []struct {
		method, path string
		allowed      []string
	}{
		{"GET", "/api/admin/v1/me", []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer"}},
		{"POST", "/api/admin/v1/me/password", []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer"}},
		{"GET", "/api/admin/v1/customers", []string{"super_admin", "cdn_operator", "cdn_viewer"}},
		{"POST", "/api/admin/v1/customers", []string{"super_admin", "cdn_operator"}},
		{"GET", "/api/admin/v1/roles", []string{"super_admin"}},
		{"GET", "/api/user/v1/me", []string{"super_admin", "cdn_customer"}}, // Portal isolation separately rejects the administrator token.
	} {
		for _, role := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer", "platform:admin", "sys:machine"} {
			allowed, err := e.role.authorizer.Engine().IsAuthorized(e.ctx, authzEngine.Subject(role), authzEngine.Action(test.method), authzEngine.Resource(test.path), "0")
			require.NoError(t, err)
			want := false
			for _, item := range test.allowed {
				want = want || role == item
			}
			require.Equal(t, want, allowed, "%s %s %s", role, test.method, test.path)
		}
	}
}
