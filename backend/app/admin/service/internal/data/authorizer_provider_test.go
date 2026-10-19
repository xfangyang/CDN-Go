package data

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-crud/viewer"
	"github.com/tx7do/go-utils/trans"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/permission"
	"cdn-go/app/admin/service/internal/data/ent/rolepermission"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"
)

type authorizerRoleRepoStub struct {
	list   func(context.Context, *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error)
	apiIDs func(context.Context, uint32) ([]uint32, error)
}

func (s authorizerRoleRepoStub) List(ctx context.Context, req *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error) {
	return s.list(ctx, req)
}
func (s authorizerRoleRepoStub) GetRolePermissionApiIDs(ctx context.Context, id uint32) ([]uint32, error) {
	return s.apiIDs(ctx, id)
}

type authorizerAPIRepoStub func(context.Context, []uint32) ([]*permissionV1.Api, error)

func (s authorizerAPIRepoStub) GetApiByIDs(ctx context.Context, ids []uint32) ([]*permissionV1.Api, error) {
	return s(ctx, ids)
}

// R-AUTH-06：任一仓储错误都丢弃整批策略。 / Any repository error aborts the entire policy snapshot.
func TestAuthorizerProvider_R_AUTH_06_PropagatesRepositoryFailures(t *testing.T) {
	for _, stage := range []string{"roles", "role permissions", "APIs"} {
		t.Run(stage, func(t *testing.T) {
			boom := errors.New("injected authorization repository failure")
			roleRepo := authorizerRoleRepoStub{
				list: func(context.Context, *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error) {
					if stage == "roles" {
						return nil, boom
					}
					return &permissionV1.ListRoleResponse{Items: []*permissionV1.Role{
						{Id: trans.Ptr(uint32(1)), Status: permissionV1.Role_ON.Enum(), Code: trans.Ptr("platform:admin")},
						{Id: trans.Ptr(uint32(2)), Status: permissionV1.Role_ON.Enum(), Code: trans.Ptr("platform:viewer")},
					}}, nil
				},
				apiIDs: func(_ context.Context, id uint32) ([]uint32, error) {
					if stage == "role permissions" && id == 2 {
						return nil, boom
					}
					return []uint32{id}, nil
				},
			}
			apiCalls := 0
			provider := &AuthorizerProvider{
				log: bLogger.NewHelper(bLogger.NopLogger()), roleRepo: roleRepo, registry: authorizerTestRegistry(t),
				apiRepo: authorizerAPIRepoStub(func(_ context.Context, ids []uint32) ([]*permissionV1.Api, error) {
					apiCalls++
					if stage == "APIs" && ids[0] == 2 {
						return nil, boom
					}
					return []*permissionV1.Api{{Path: trans.Ptr("/api/admin/v1/users"), Method: trans.Ptr("GET"), Status: permissionV1.Api_ON.Enum()}}, nil
				}),
			}
			result, err := provider.ProvidePolicies(context.Background())
			require.ErrorIs(t, err, boom)
			assert.Nil(t, result, "partial policies must never escape a failed snapshot")
			if stage == "roles" {
				assert.Zero(t, apiCalls)
			} else {
				assert.Positive(t, apiCalls)
			}
		})
	}
}

// R-AUTH-06：保留取消和超时，跳过空 API 集合。 / System reads preserve cancellation and deadlines and skip empty API sets.
func TestAuthorizerProvider_R_AUTH_06_SystemContextAndMapping(t *testing.T) {
	type traceKey struct{}
	deadline := time.Now().Add(time.Minute)
	base, cancel := context.WithDeadline(context.WithValue(context.Background(), traceKey{}, "test-trace"), deadline)
	defer cancel()
	checkContext := func(ctx context.Context) {
		t.Helper()
		vc, ok := viewer.FromContext(ctx)
		require.True(t, ok)
		require.True(t, vc.IsSystemContext())
		gotDeadline, ok := ctx.Deadline()
		require.True(t, ok)
		assert.Equal(t, deadline, gotDeadline)
		assert.Equal(t, "test-trace", ctx.Value(traceKey{}))
	}
	var roleIDs []uint32
	provider := &AuthorizerProvider{
		log: bLogger.NewHelper(bLogger.NopLogger()), registry: authorizerTestRegistry(t),
		roleRepo: authorizerRoleRepoStub{
			list: func(ctx context.Context, req *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error) {
				checkContext(ctx)
				require.True(t, req.GetNoPaging())
				return &permissionV1.ListRoleResponse{Items: []*permissionV1.Role{
					{Id: trans.Ptr(uint32(1)), Status: permissionV1.Role_ON.Enum(), Code: trans.Ptr("platform:admin"), TenantId: trans.Ptr(uint32(0))},
					{Id: trans.Ptr(uint32(2)), Status: permissionV1.Role_ON.Enum(), Code: trans.Ptr("platform:empty")},
					{Id: trans.Ptr(uint32(3)), Status: permissionV1.Role_ON.Enum(), Code: trans.Ptr(constants.TenantAdminTemplateRoleCode)},
					{Id: trans.Ptr(uint32(4)), Status: permissionV1.Role_OFF.Enum(), Code: trans.Ptr("platform:disabled")},
				}}, nil
			},
			apiIDs: func(ctx context.Context, id uint32) ([]uint32, error) {
				checkContext(ctx)
				roleIDs = append(roleIDs, id)
				if id == 2 {
					return nil, nil
				}
				return []uint32{42}, nil
			},
		},
		apiRepo: authorizerAPIRepoStub(func(ctx context.Context, ids []uint32) ([]*permissionV1.Api, error) {
			checkContext(ctx)
			require.Equal(t, []uint32{42}, ids)
			return []*permissionV1.Api{{Path: trans.Ptr("/api/admin/v1/users/{id}"), Method: trans.Ptr("GET"), Status: permissionV1.Api_ON.Enum()}}, nil
		}),
	}
	policies, err := provider.ProvidePolicies(base)
	require.NoError(t, err)
	assert.Equal(t, []uint32{1, 2}, roleIDs, "template and disabled roles must not be granted")
	assert.Equal(t, authorizer.PermissionDataMap{"platform:admin": {
		{Path: "/api/admin/v1/users/{id}", Method: "GET", Domain: "0"},
	}}, policies)

	cancel()
	provider.roleRepo = authorizerRoleRepoStub{list: func(ctx context.Context, _ *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error) {
		checkContext(ctx)
		return nil, ctx.Err()
	}}
	policies, err = provider.ProvidePolicies(base)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, policies)
}

// R-AUTH-06：空仓储响应导致初始化错误。 / Missing repository responses fail initialization without panicking.
func TestAuthorizerProvider_R_AUTH_06_RejectsMissingRoleResponse(t *testing.T) {
	provider := &AuthorizerProvider{
		log: bLogger.NewHelper(bLogger.NopLogger()), registry: authorizerTestRegistry(t),
		roleRepo: authorizerRoleRepoStub{list: func(context.Context, *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error) {
			return nil, nil
		}},
	}
	policies, err := provider.ProvidePolicies(context.Background())
	require.Error(t, err)
	assert.Nil(t, policies)
}

func authorizerTestRegistry(t *testing.T) *routepolicy.Registry {
	t.Helper()
	registry, err := routepolicy.New([]routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/users", Permission: "user:view", Operation: "list", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/users/{id}", Permission: "user:view", Operation: "get", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/public", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	return registry
}

// R-AUTH-06：停用、未登记或公开 API 不生成受保护策略。 / Disabled, undeclared and public APIs cannot form protected policies.
func TestAuthorizerProvider_R_AUTH_06_OnlyEnabledDeclaredAPIs(t *testing.T) {
	provider := &AuthorizerProvider{
		log: bLogger.NewHelper(bLogger.NopLogger()), registry: authorizerTestRegistry(t),
		roleRepo: authorizerRoleRepoStub{
			list: func(context.Context, *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error) {
				return &permissionV1.ListRoleResponse{Items: []*permissionV1.Role{{Id: trans.Ptr(uint32(1)), Status: permissionV1.Role_ON.Enum(), Code: trans.Ptr("platform:admin")}}}, nil
			},
			apiIDs: func(context.Context, uint32) ([]uint32, error) { return []uint32{1, 2, 3, 4}, nil },
		},
		apiRepo: authorizerAPIRepoStub(func(context.Context, []uint32) ([]*permissionV1.Api, error) {
			return []*permissionV1.Api{
				{Path: trans.Ptr("/api/admin/v1/users"), Method: trans.Ptr("GET"), Status: permissionV1.Api_ON.Enum()},
				{Path: trans.Ptr("/api/admin/v1/users/{id}"), Method: trans.Ptr("GET"), Status: permissionV1.Api_OFF.Enum()},
				{Path: trans.Ptr("/api/admin/v1/undeclared"), Method: trans.Ptr("GET"), Status: permissionV1.Api_ON.Enum()},
				{Path: trans.Ptr("/public"), Method: trans.Ptr("GET"), Status: permissionV1.Api_ON.Enum()},
			}, nil
		}),
	}
	policies, err := provider.ProvidePolicies(context.Background())
	require.NoError(t, err)
	assert.Equal(t, authorizer.PermissionDataMap{"platform:admin": {{Path: "/api/admin/v1/users", Method: "GET", Domain: "0"}}}, policies)
	provider.registry = nil
	policies, err = provider.ProvidePolicies(context.Background())
	require.Error(t, err)
	assert.Nil(t, policies)
}

// R-AUTH-06：实际查询排除停用权限、停用关联和 DENY。 / Production queries exclude disabled permissions, disabled links and DENY links.
func TestAuthorizerProvider_R_AUTH_06_ActivePermissionQuery(t *testing.T) {
	client := enttest.NewEntClientForTest(t)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	registry, err := routepolicy.New([]routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/fixture", Operation: "test", Permission: "test:permission:0", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	roles := activeAuthorizerRoles{RoleRepo: &RoleRepo{entClient: client}, registry: registry}
	_, err = client.Client().Role.Create().SetID(1).SetCode("test-only-custom-role").SetName("test-only-custom-role").Save(ctx)
	require.NoError(t, err)
	_, err = client.Client().Api.Create().SetID(100).SetPath("/api/admin/v1/fixture").SetMethod("GET").Save(ctx)
	require.NoError(t, err)
	for i, tc := range []struct {
		status     permission.Status
		linkStatus rolepermission.Status
		effect     rolepermission.Effect
	}{
		{permission.StatusOn, rolepermission.StatusOn, rolepermission.EffectAllow},
		{permission.StatusOff, rolepermission.StatusOn, rolepermission.EffectAllow},
		{permission.StatusOn, rolepermission.StatusOff, rolepermission.EffectAllow},
		{permission.StatusOn, rolepermission.StatusOn, rolepermission.EffectDeny},
	} {
		perm, err := client.Client().Permission.Create().SetName(fmt.Sprintf("test-permission-%d", i)).SetCode(fmt.Sprintf("test:permission:%d", i)).SetStatus(tc.status).Save(ctx)
		require.NoError(t, err)
		_, err = client.Client().RolePermission.Create().SetTenantID(0).SetRoleID(1).SetPermissionID(perm.ID).SetStatus(tc.linkStatus).SetEffect(tc.effect).Save(ctx)
		require.NoError(t, err)
		_, err = client.Client().PermissionApi.Create().SetPermissionID(perm.ID).SetAPIID(uint32(i + 100)).Save(ctx)
		require.NoError(t, err)
	}
	ids, err := roles.GetRolePermissionApiIDs(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, []uint32{100}, ids)
	ids, err = roles.GetRolePermissionApiIDs(ctx, 999)
	require.NoError(t, err)
	assert.Empty(t, ids)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	ids, err = roles.GetRolePermissionApiIDs(canceled, 1)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, ids)
}
