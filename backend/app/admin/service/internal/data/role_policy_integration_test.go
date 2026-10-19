//go:build integration

package data

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/rolepermission"
	"cdn-go/pkg/authorizer"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/routepolicy"
	"github.com/stretchr/testify/require"
	entCrud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/trans"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// Compare stored fields, excluding Ent's internal driver/hook configuration. / 对比全部持久化字段。
func m203Snapshot(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

// M2-03 / U-027 / R-AUTH-09: use real PostgreSQL and the production audit driver, including rollback and token revisions.
func TestM203PostgresRolePolicyTransactions(t *testing.T) {
	client := idempotencyPostgres(t, true)
	wrapped := entCrud.NewEntClient[*ent.Client](client, nil)
	ctx := appViewer.NewSystemViewerContext(context.Background())
	bctx := bootstrap.NewContextWithParam(ctx, nil, &conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}}, bLogger.NopLogger())
	roles := NewRoleRepoForTest(wrapped)
	users := NewUserRepo(bctx, wrapped, NewUserRoleRepo(bctx, wrapped), NewUserOrgUnitRepo(bctx, wrapped), NewUserPositionRepo(bctx, wrapped), nil)
	security := NewAccountSecurityRepo(wrapped, users, roles, nil)
	registry, err := routepolicy.New([]routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/customers", Operation: "test/List", Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/customers", Operation: "test/Create", Permission: "cdn:customer:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/roles", Operation: "test/Roles", Permission: "role:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/me", Operation: "test/Me", Permission: "me:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/me", Operation: "test/UserMe", Permission: "cdn:account:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	matrix, err := biz.BuiltinRolePermissions(registry)
	require.NoError(t, err)
	ids := make(map[string]uint32)
	for _, codes := range matrix {
		for _, code := range codes {
			if ids[code] != 0 {
				continue
			}
			item, err := client.Permission.Create().SetID(uint32(400 + len(ids))).SetCode(code).SetName("test-only-" + code).Save(ctx)
			require.NoError(t, err)
			ids[code] = item.ID
		}
	}
	roleIDs := make(map[string]uint32)
	for _, code := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer", "test-only-custom"} {
		item, err := client.Role.Create().SetID(uint32(800 + len(roleIDs))).SetTenantID(0).SetType("SYSTEM").SetCode(code).SetName("test-only-" + code).Save(ctx)
		require.NoError(t, err)
		roleIDs[code] = item.ID
	}
	// Existing custom grants remain byte-for-byte; a legacy sensitive grant must not bypass super_admin-only policy.
	for _, code := range []string{"cdn:customer:view", "role:view"} {
		require.NoError(t, client.RolePermission.Create().SetRoleID(roleIDs["test-only-custom"]).SetPermissionID(ids[code]).SetTenantID(0).Exec(ctx))
	}
	customLinks, err := client.RolePermission.Query().Where(rolepermission.RoleIDEQ(roleIDs["test-only-custom"])).All(ctx)
	require.NoError(t, err)
	account, err := users.Create(ctx, &identityV1.CreateUserRequest{Data: &identityV1.User{Username: trans.Ptr("test-only-m203-admin"), TenantId: trans.Ptr(uint32(0)), UserType: trans.Ptr("ADMIN"), Status: identityV1.User_NORMAL.Enum(), RoleIds: []uint32{roleIDs["cdn_viewer"]}}})
	require.NoError(t, err)
	assignments, err := client.UserRole.Query().All(ctx)
	require.NoError(t, err)
	require.NoError(t, roles.ReconcileBuiltinRolePermissions(ctx, registry))
	assertMatrix := func() {
		t.Helper()
		for code, codes := range matrix {
			got, err := roles.rolePermissionRepo.ListPermissionIDs(ctx, roleIDs[code])
			require.NoError(t, err)
			want := make([]uint32, 0, len(codes))
			for _, permission := range codes {
				want = append(want, ids[permission])
			}
			sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			require.Equal(t, want, got, code)
			item, err := client.Role.Get(ctx, roleIDs[code])
			require.NoError(t, err)
			require.Equal(t, code, *item.Code)
		}
		for code, id := range ids {
			item, err := client.Permission.Get(ctx, id)
			require.NoError(t, err)
			require.Equal(t, code, *item.Code)
		}
		after, err := client.UserRole.Query().All(ctx)
		require.NoError(t, err)
		require.JSONEq(t, m203Snapshot(t, assignments), m203Snapshot(t, after))
		afterLinks, err := client.RolePermission.Query().Where(rolepermission.RoleIDEQ(roleIDs["test-only-custom"])).All(ctx)
		require.NoError(t, err)
		require.JSONEq(t, m203Snapshot(t, customLinks), m203Snapshot(t, afterLinks))
	}
	assertMatrix()
	stable, err := security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.NoError(t, roles.ReconcileBuiltinRolePermissions(ctx, registry))
	again, err := security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.Equal(t, stable.Version, again.Version, "idempotent calibration does not revoke unchanged sessions")

	// Reconciliation is atomic: a failure after removing an unsafe grant restores the original state.
	require.NoError(t, client.RolePermission.Create().SetTenantID(0).SetRoleID(roleIDs["cdn_viewer"]).SetPermissionID(ids["cdn:customer:manage"]).Exec(ctx))
	_, err = client.RolePermission.Delete().Where(rolepermission.RoleIDEQ(roleIDs["cdn_viewer"]), rolepermission.PermissionIDEQ(ids["cdn:customer:view"])).Exec(ctx)
	require.NoError(t, err)
	unsafeBefore, err := client.RolePermission.Query().Where(rolepermission.RoleIDEQ(roleIDs["cdn_viewer"])).All(ctx)
	require.NoError(t, err)
	fail := true
	client.RolePermission.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpCreate) {
				return nil, errors.New("test-only calibration failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	require.Error(t, roles.ReconcileBuiltinRolePermissions(ctx, registry))
	unsafeAfter, err := client.RolePermission.Query().Where(rolepermission.RoleIDEQ(roleIDs["cdn_viewer"])).All(ctx)
	require.NoError(t, err)
	require.JSONEq(t, m203Snapshot(t, unsafeBefore), m203Snapshot(t, unsafeAfter))
	fail = false
	require.NoError(t, roles.ReconcileBuiltinRolePermissions(ctx, registry))
	assertMatrix()
	for _, code := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer", "cdn_customer"} {
		require.Error(t, roles.Update(ctx, &permissionV1.UpdateRoleRequest{Id: roleIDs[code], Data: &permissionV1.Role{Permissions: []uint32{ids["role:view"]}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"permissions"}}}))
		require.Error(t, roles.Delete(ctx, &permissionV1.DeleteRoleRequest{QueryBy: &permissionV1.DeleteRoleRequest_Id{Id: roleIDs[code]}}))
	}
	// Production Casbin honors safe custom grants and filters existing reserved ones without deleting them.
	authz, err := authorizer.NewAuthorizer(bctx, NewAuthorizerProvider(bctx, roles, NewApiRepoForTest(wrapped), registry))
	require.NoError(t, err)
	t.Cleanup(authz.Close)
	for _, route := range registry.Routes() {
		require.NoError(t, client.Api.Create().SetMethod(route.Method).SetPath(route.Path).Exec(ctx))
	}
	require.NoError(t, NewPermissionRepoForTest(wrapped).RebuildRouteBindings(ctx, registry))
	require.NoError(t, authz.ResetPolicies(ctx))
	for _, row := range []struct {
		role, method, path string
		allowed            bool
	}{
		{"cdn_viewer", "GET", "/api/admin/v1/customers", true},
		{"cdn_viewer", "POST", "/api/admin/v1/customers", false},
		{"cdn_operator", "POST", "/api/admin/v1/customers", true},
		{"cdn_finance", "GET", "/api/admin/v1/customers", false},
		{"super_admin", "GET", "/api/admin/v1/roles", true},
		{"test-only-custom", "GET", "/api/admin/v1/roles", false},
		{"test-only-custom", "GET", "/api/admin/v1/customers", true},
	} {
		allowed, err := authz.Engine().IsAuthorized(ctx, authzEngine.Subject(row.role), authzEngine.Action(row.method), authzEngine.Resource(row.path), "0")
		require.NoError(t, err)
		require.Equal(t, row.allowed, allowed, "%+v", row)
	}
	codes, err := roles.EffectivePermissionCodes(ctx, []uint32{roleIDs["test-only-custom"]})
	require.NoError(t, err)
	require.Equal(t, []string{"cdn:customer:view"}, codes)
	customAccount, err := users.Create(ctx, &identityV1.CreateUserRequest{Data: &identityV1.User{Username: trans.Ptr("test-only-m203-custom"), TenantId: trans.Ptr(uint32(0)), UserType: trans.Ptr("ADMIN"), RoleIds: []uint32{roleIDs["test-only-custom"]}}})
	require.NoError(t, err)
	customState, err := security.Security(ctx, customAccount.GetId())
	require.NoError(t, err)
	// Existing reserved grants survive metadata edits; an explicit custom policy edit can revoke them.
	require.NoError(t, roles.Update(ctx, &permissionV1.UpdateRoleRequest{Id: roleIDs["test-only-custom"], Data: &permissionV1.Role{Description: trans.Ptr("test-only retained")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"description"}}}))
	require.NoError(t, security.ValidateRefreshIdentity(ctx, customAccount.GetId(), "cdn-admin", customState.Version))
	require.Error(t, roles.Update(ctx, &permissionV1.UpdateRoleRequest{Id: roleIDs["test-only-custom"], Data: &permissionV1.Role{Permissions: []uint32{ids["role:view"]}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"permissions"}}}))
	require.NoError(t, roles.Update(ctx, &permissionV1.UpdateRoleRequest{Id: roleIDs["test-only-custom"], Data: &permissionV1.Role{Permissions: []uint32{ids["cdn:customer:manage"]}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"permissions"}}}))
	require.Error(t, security.ValidateRefreshIdentity(ctx, customAccount.GetId(), "cdn-admin", customState.Version))
	customState, err = security.Security(ctx, customAccount.GetId())
	require.NoError(t, err)
	require.NoError(t, roles.Delete(ctx, &permissionV1.DeleteRoleRequest{QueryBy: &permissionV1.DeleteRoleRequest_Id{Id: roleIDs["test-only-custom"]}}))
	require.Error(t, security.ValidateRefreshIdentity(ctx, customAccount.GetId(), "cdn-admin", customState.Version))
	remaining, err := users.ListRoleIDsByUserID(ctx, customAccount.GetId())
	require.NoError(t, err)
	require.Empty(t, remaining)

	state, err := security.Security(ctx, account.GetId())
	require.NoError(t, err)
	payload := &authenticationV1.UserTokenPayload{UserId: account.GetId(), Audience: "cdn-admin", UserType: "ADMIN", Roles: []string{"cdn_viewer"}, SecurityVersion: state.Version}
	require.NoError(t, security.ValidateIdentity(ctx, payload))
	require.NoError(t, users.Update(ctx, &identityV1.UpdateUserRequest{Id: account.GetId(), Data: &identityV1.User{RoleIds: []uint32{roleIDs["cdn_operator"]}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"role_ids"}}}))
	require.Error(t, security.ValidateIdentity(ctx, payload))
	require.Error(t, security.ValidateRefreshIdentity(ctx, account.GetId(), "cdn-admin", state.Version))
	newState, err := security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.Equal(t, state.Version+1, newState.Version)
	// A disable/enable cycle cannot resurrect the old administrator session.
	for _, status := range []identityV1.User_Status{identityV1.User_DISABLED, identityV1.User_NORMAL} {
		require.NoError(t, users.Update(ctx, &identityV1.UpdateUserRequest{Id: account.GetId(), Data: &identityV1.User{Status: status.Enum()}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"status"}}}))
	}
	require.Error(t, security.ValidateRefreshIdentity(ctx, account.GetId(), "cdn-admin", newState.Version))
	currentState, err := security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.Equal(t, newState.Version+2, currentState.Version)
	// Failure to revoke proofs rolls back account-role changes as well.
	client.AccountSecurity.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, errors.New("test-only revision write failure")
		})
	})
	require.Error(t, users.Update(ctx, &identityV1.UpdateUserRequest{Id: account.GetId(), Data: &identityV1.User{RoleIds: []uint32{roleIDs["cdn_viewer"]}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"role_ids"}}}))
	actual, err := users.ListRoleIDsByUserID(ctx, account.GetId())
	require.NoError(t, err)
	require.Equal(t, []uint32{roleIDs["cdn_operator"]}, actual)
}
