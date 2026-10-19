package service

import (
	"context"
	"errors"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/password"
	"github.com/tx7do/go-utils/trans"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/types/known/emptypb"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	entAPI "cdn-go/app/admin/service/internal/data/ent/api"
	entPermission "cdn-go/app/admin/service/internal/data/ent/permission"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
)

type bootstrapTestEnv struct {
	client     *ent.Client
	ctx        context.Context
	api        *ApiService
	permission *PermissionService
	role       *RoleService
	menu       *MenuService
	user       *UserService
}

func newBootstrapTestEnv(t *testing.T, override ...*routepolicy.Registry) *bootstrapTestEnv {
	t.Helper()
	client := enttest.NewEntClientForTest(t)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	bctx := bootstrap.NewContextWithParam(context.Background(), nil,
		&conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}}, bLogger.NopLogger())
	registry, err := routepolicy.New([]routepolicy.Route{
		{Method: "POST", Path: "/api/admin/v1/login", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/users", Operation: "test/users/List", Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/events", Operation: "test/events/Subscribe", Permission: constants.SystemAccessBackendPermissionCode, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	if len(override) > 0 {
		registry = override[0]
	}
	apiRepo, roleRepo := data.NewApiRepoForTest(client), data.NewRoleRepoForTest(client)
	authz, err := authorizer.NewAuthorizer(bctx, data.NewAuthorizerProvider(bctx, roleRepo, apiRepo, registry))
	require.NoError(t, err)
	t.Cleanup(authz.Close)
	api := NewApiService(bctx, apiRepo, authz)
	api.RegisterRoutePolicy(registry)
	menuRepo := data.NewMenuRepoForTest(client)
	permission := NewPermissionService(bctx, data.NewPermissionRepoForTest(client), data.NewPermissionGroupRepoForTest(client), menuRepo, apiRepo, roleRepo, authz)
	permission.RegisterRoutePolicy(registry)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	credentials := data.NewUserCredentialRepoForTest(client, password.NewBCryptCrypto(), data.NewConfigRepoForTest(client, rdb))
	userRepo := data.NewUserRepo(bctx, client, data.NewUserRoleRepo(bctx, client), data.NewUserOrgUnitRepo(bctx, client), data.NewUserPositionRepo(bctx, client), nil)
	user := NewUserService(bctx, userRepo, roleRepo, credentials, nil, nil, nil, nil, nil)
	user.initialPassword = func() ([]byte, error) { return []byte(constants.DefaultUserPassword), nil }
	return &bootstrapTestEnv{
		client: client.Client(), ctx: ctx, api: api, permission: permission,
		role: NewRoleService(bctx, authz, roleRepo, nil), menu: NewMenuService(bctx, menuRepo),
		user: user,
	}
}

func (e *bootstrapTestEnv) run(ctx context.Context) error {
	return BootstrapPermissions(ctx, e.role, e.api, e.permission, e.menu, e.user)
}

// R-AUTH-06 / M0-03: 构造不播种，显式初始化提供内部身份并建立账号角色关系。 / Bootstrap supplies identity and account-role bindings.
// 关系就绪后加载真实 Casbin 策略。 / Load real Casbin policies after all bindings are ready.
func TestBootstrapPermissionsInitializesAccountAndRegisteredRoutes(t *testing.T) {
	e := newBootstrapTestEnv(t)
	count, err := e.client.Api.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	count, err = e.client.User.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)

	// 已有自定义权限和角色不能导致种子关联错位。 / Existing custom rows must not shift seed bindings to wrong IDs.
	require.NoError(t, e.permission.permissionRepo.Create(e.ctx, &permissionV1.CreatePermissionRequest{Data: &permissionV1.Permission{
		Code: trans.Ptr("custom:read"), Name: trans.Ptr("custom"), Status: permissionV1.Permission_ON.Enum(),
	}}))
	require.NoError(t, e.role.roleRepo.Create(e.ctx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{
		Code: trans.Ptr("custom:role"), Name: trans.Ptr("custom"), Status: permissionV1.Role_ON.Enum(), Type: permissionV1.Role_SYSTEM.Enum(),
	}}))
	require.NoError(t, e.run(context.Background()))
	apis, err := e.client.Api.Query().All(e.ctx)
	require.NoError(t, err)
	require.Len(t, apis, 3, "dormant tenant proto/OpenAPI entries must not become active APIs")
	users, err := e.user.userRepo.List(e.ctx, allPermissionsRequest())
	require.NoError(t, err)
	require.Len(t, users.Items, 1)
	uid, err := e.user.userCredentialRepo.FindUserCredential(e.ctx, 0, authenticationV1.UserCredential_USERNAME,
		constants.DefaultAdminUserName, constants.DefaultUserPassword, false)
	require.NoError(t, err)
	require.Equal(t, users.Items[0].GetId(), uid)
	roles, err := e.role.roleRepo.List(e.ctx, allPermissionsRequest())
	require.NoError(t, err)
	var platformRoleID uint32
	for _, role := range roles.Items {
		if role.GetCode() == constants.SuperAdminRoleCode {
			platformRoleID = role.GetId()
		}
	}
	require.Greater(t, platformRoleID, uint32(1))
	require.Contains(t, users.Items[0].RoleIds, platformRoleID)
	allowed, err := e.api.authorizer.Engine().IsAuthorized(e.ctx, constants.SuperAdminRoleCode, "GET", "/api/admin/v1/users", "0")
	require.NoError(t, err)
	require.True(t, allowed)
	allowed, err = e.api.authorizer.Engine().IsAuthorized(e.ctx, constants.SuperAdminRoleCode, "GET", "/events", "0")
	require.NoError(t, err)
	require.True(t, allowed)
	sse, err := e.client.Api.Query().Where(entAPI.PathEQ("/events")).Only(e.ctx)
	require.NoError(t, err)
	access, err := e.permission.permissionRepo.Get(e.ctx, &permissionV1.GetPermissionRequest{QueryBy: &permissionV1.GetPermissionRequest_Code{Code: constants.SystemAccessBackendPermissionCode}})
	require.NoError(t, err)
	require.Contains(t, access.GetApiIds(), sse.ID)
}

// M0-R1 / R-AUTH-06：重建绑定删除手工关联，资源 ID 和角色权限分配保持。 / Rebuild bindings while preserving IDs and role assignments.
func TestBootstrapPermissionsRepeatRemovesUndeclaredBindings(t *testing.T) {
	e := newBootstrapTestEnv(t)
	require.NoError(t, e.run(context.Background()))
	apisBefore, err := e.client.Api.Query().All(e.ctx)
	require.NoError(t, err)
	permissionsBefore, err := e.client.Permission.Query().All(e.ctx)
	require.NoError(t, err)
	usersAPI, err := e.client.Api.Query().Where(entAPI.PathEQ("/api/admin/v1/users")).Only(e.ctx)
	require.NoError(t, err)
	require.NoError(t, e.permission.permissionRepo.Create(e.ctx, &permissionV1.CreatePermissionRequest{Data: &permissionV1.Permission{
		Code: trans.Ptr("custom:manual"), Name: trans.Ptr("manual grant"), Status: permissionV1.Permission_ON.Enum(), ApiIds: []uint32{usersAPI.ID},
	}}))
	custom, err := e.client.Permission.Query().Where(entPermission.CodeEQ("custom:manual")).Only(e.ctx)
	require.NoError(t, err)
	require.NoError(t, e.role.roleRepo.Create(e.ctx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{
		Code: trans.Ptr("custom:role"), Name: trans.Ptr("custom role"), Status: permissionV1.Role_ON.Enum(),
		Type: permissionV1.Role_SYSTEM.Enum(), Permissions: []uint32{custom.ID},
	}}))
	require.NoError(t, e.api.authorizer.ResetPolicies(e.ctx))
	beforeAllowed, err := e.api.authorizer.Engine().IsAuthorized(e.ctx, "custom:role", "GET", "/api/admin/v1/users", "0")
	require.NoError(t, err)
	require.False(t, beforeAllowed, "manual bindings cannot authorize even before synchronization")

	require.NoError(t, e.run(context.Background()))
	requestCtx := auth.NewContext(e.ctx, &authenticationV1.UserTokenPayload{UserId: 1})
	_, err = e.api.SyncApis(requestCtx, &emptypb.Empty{})
	require.NoError(t, err)
	_, err = e.permission.SyncPermissions(requestCtx, &emptypb.Empty{})
	require.NoError(t, err)
	for _, old := range apisBefore {
		current, getErr := e.client.Api.Get(e.ctx, old.ID)
		require.NoError(t, getErr)
		require.Equal(t, old.Path, current.Path)
	}
	for _, old := range permissionsBefore {
		current, getErr := e.client.Permission.Get(e.ctx, old.ID)
		require.NoError(t, getErr)
		require.Equal(t, old.Code, current.Code)
	}
	grant, err := e.permission.permissionRepo.Get(e.ctx, &permissionV1.GetPermissionRequest{QueryBy: &permissionV1.GetPermissionRequest_Id{Id: custom.ID}})
	require.NoError(t, err)
	require.Empty(t, grant.GetApiIds())
	allowed, err := e.api.authorizer.Engine().IsAuthorized(e.ctx, "custom:role", "GET", "/api/admin/v1/users", "0")
	require.NoError(t, err)
	require.False(t, allowed)
	credentials, err := e.client.UserCredential.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, credentials)
}

// M0-R1 / R-AUTH-06：缺少主权限或系统权限时拒绝重建，原绑定不受部分修改。 / Missing registry permissions fail atomically.
func TestM0R1MissingRegisteredPermissionFailsBindingRebuild(t *testing.T) {
	for _, code := range []string{"user:view", constants.SystemPlatformAdminPermissionCode} {
		t.Run(code, func(t *testing.T) {
			e := newBootstrapTestEnv(t)
			require.NoError(t, e.run(context.Background()))
			// 保留权限行及其绑定，只移走登记编码，模拟数据库中的缺项。 / Preserve rows and bindings while removing the registered code.
			_, err := e.client.Permission.Update().Where(entPermission.CodeEQ(code)).SetCode("test:missing-code").Save(e.ctx)
			require.NoError(t, err)
			before, err := e.client.PermissionApi.Query().All(e.ctx)
			require.NoError(t, err)
			require.NotEmpty(t, before)
			err = e.permission.syncSystemRoutePermissions(e.ctx)
			require.ErrorContains(t, err, "registered permission \""+code+"\" is missing")
			after, err := e.client.PermissionApi.Query().All(e.ctx)
			require.NoError(t, err)
			require.Len(t, after, len(before))
			for i, binding := range before {
				require.Equal(t, binding.ID, after[i].ID)
				require.Equal(t, binding.PermissionID, after[i].PermissionID)
				require.Equal(t, binding.APIID, after[i].APIID)
			}
		})
	}
}

// M0-R1 / R-AUTH-06：公开同步入口不能吞掉系统权限缺失。 / Propagate missing system permission errors through synchronization.
func TestM0R1APISyncRejectsMissingSystemPermission(t *testing.T) {
	e := newBootstrapTestEnv(t)
	require.NoError(t, e.run(context.Background()))
	_, err := e.client.Permission.Update().Where(entPermission.CodeEQ(constants.SystemPlatformAdminPermissionCode)).SetCode("test:missing-system-code").Save(e.ctx)
	require.NoError(t, err)
	ctx := auth.NewContext(e.ctx, &authenticationV1.UserTokenPayload{UserId: 1})
	_, err = e.api.SyncApis(ctx, &emptypb.Empty{})
	require.ErrorContains(t, err, "registered permission \""+constants.SystemPlatformAdminPermissionCode+"\" is missing")
}

// R-AUTH-06 / M0-03: 登记表缺失或存储操作取消时启动失败。 / Missing inventory or canceled storage work must stop startup.
func TestBootstrapPermissionsReturnsInitializationErrors(t *testing.T) {
	e := newBootstrapTestEnv(t)
	e.api.RegisterRoutePolicy(nil)
	require.ErrorContains(t, e.run(context.Background()), "dependencies are incomplete")
	e.api.RegisterRoutePolicy(e.permission.routePolicy)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorContains(t, e.run(ctx), "initialize registered APIs")
	count, err := e.client.User.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}

// M0-03: 同码新增路由并入原权限。 / New routes with the same code join the existing permission.
// 权限 ID 和角色授权保持。 / Preserve permission IDs and role grants.
func TestBootstrapPermissionsSyncMergesNewAPIsForExistingCode(t *testing.T) {
	// M2-03 / U-019: preserve the custom-grant regression using customer business, since administrator-account APIs are now super_admin-only.
	initial, err := routepolicy.New([]routepolicy.Route{{Method: "GET", Path: "/api/admin/v1/customers", Operation: "test/customers/List", Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead}})
	require.NoError(t, err)
	e := newBootstrapTestEnv(t, initial)
	require.NoError(t, e.run(context.Background()))
	permission, err := e.client.Permission.Query().Where(entPermission.CodeEQ("cdn:customer:view")).Only(e.ctx)
	require.NoError(t, err)
	require.NoError(t, e.role.roleRepo.Create(e.ctx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{
		Code: trans.Ptr("custom:viewer"), Name: trans.Ptr("custom viewer"), Status: permissionV1.Role_ON.Enum(),
		Type: permissionV1.Role_SYSTEM.Enum(), Permissions: []uint32{permission.ID},
	}}))
	before, err := e.permission.permissionRepo.Get(e.ctx, &permissionV1.GetPermissionRequest{QueryBy: &permissionV1.GetPermissionRequest_Id{Id: permission.ID}})
	require.NoError(t, err)
	routes := e.api.routePolicy.Routes()
	routes = append(routes, routepolicy.Route{Method: "GET", Path: "/api/admin/v1/customers/{id}", Operation: "test/customers/Get", Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead})
	registry, err := routepolicy.New(routes)
	require.NoError(t, err)
	e.api.RegisterRoutePolicy(registry)
	e.permission.RegisterRoutePolicy(registry)
	// 同步替换策略提供者，模拟生产装配统一登记表。 / Update the provider to use the same validated registry as production.
	bctx := bootstrap.NewContextWithParam(context.Background(), nil, &conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}}, bLogger.NopLogger())
	authz, err := authorizer.NewAuthorizer(bctx, data.NewAuthorizerProvider(bctx, e.role.roleRepo, e.api.repo, registry))
	require.NoError(t, err)
	e.api.authorizer, e.permission.authorizer, e.role.authorizer = authz, authz, authz
	ctx := auth.NewContext(e.ctx, &authenticationV1.UserTokenPayload{UserId: 1})
	_, err = e.api.SyncApis(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	after, err := e.permission.permissionRepo.Get(e.ctx, &permissionV1.GetPermissionRequest{QueryBy: &permissionV1.GetPermissionRequest_Id{Id: permission.ID}})
	require.NoError(t, err)
	require.Equal(t, before.GetName(), after.GetName())
	require.Subset(t, after.ApiIds, before.ApiIds)
	require.Len(t, after.ApiIds, len(before.ApiIds)+1)
	allowed, err := authz.Engine().IsAuthorized(e.ctx, "custom:viewer", "GET", "/api/admin/v1/customers/{id}", "0")
	require.NoError(t, err)
	require.True(t, allowed)
	require.NoError(t, e.run(context.Background()))
	again, err := e.permission.permissionRepo.Get(e.ctx, &permissionV1.GetPermissionRequest{QueryBy: &permissionV1.GetPermissionRequest_Id{Id: permission.ID}})
	require.NoError(t, err)
	require.Equal(t, after.ApiIds, again.ApiIds)
}

// M0-03: 首次角色写入失败不得留下部分账号或凭证。 / Failed role creation must leave no partial account or credential.
// 下次启动原子重试，不改手工授权。 / Retry atomically on the next start without changing manual grants.
func TestBootstrapPermissionsRetriesFailedAccountTransaction(t *testing.T) {
	e := newBootstrapTestEnv(t)
	fail := true
	e.client.UserRole.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if fail && mutation.Op().Is(ent.OpCreate) {
				return nil, errors.New("injected default account role assignment failure")
			}
			return next.Mutate(ctx, mutation)
		})
	})
	require.ErrorContains(t, e.run(context.Background()), "initialize default account")
	count, err := e.client.User.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	count, err = e.client.UserCredential.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	count, err = e.client.UserRole.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	fail = false
	require.NoError(t, e.run(context.Background()))
	users, err := e.user.userRepo.List(e.ctx, allPermissionsRequest())
	require.NoError(t, err)
	require.Len(t, users.Items, 1)
	require.NotEmpty(t, users.Items[0].RoleIds)
	// 后续启动不得恢复手工移除的授权。 / Later starts must preserve manual grant removal.
	_, err = e.client.UserRole.Delete().Exec(e.ctx)
	require.NoError(t, err)
	require.NoError(t, e.run(context.Background()))
	count, err = e.client.UserRole.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}
