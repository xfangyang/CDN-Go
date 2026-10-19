package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	entApi "cdn-go/app/admin/service/internal/data/ent/api"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
)

// stubAuthzProvider 返回空模型和空策略。 / Supply empty models and policies for the real Casbin test engine.
type stubAuthzProvider struct{}

func (stubAuthzProvider) ProvideModels(string) authorizer.ModelDataMap { return nil }

func (stubAuthzProvider) ProvidePolicies(context.Context) (authorizer.PermissionDataMap, error) {
	return nil, nil
}

// newApiServiceForTest 装配真实仓储、Casbin 和静默日志。 / Build real repositories and Casbin with a no-op logger.
// 策略数据使用本地桩，登记表可由用例替换。 / Use a stub policy provider and a replaceable route registry.
func newApiServiceForTest(t *testing.T, entClient *entCrud.EntClient[*ent.Client]) *ApiService {
	t.Helper()
	authz, err := authorizer.NewAuthorizer(
		bootstrap.NewContextWithParam(
			context.Background(), nil,
			&conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}},
			bLogger.NopLogger(),
		),
		stubAuthzProvider{},
	)
	require.NoError(t, err)
	registry, err := routepolicy.New([]routepolicy.Route{{Method: "GET", Path: "/api/admin/v1/users", Operation: "test/users/List", Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead}})
	require.NoError(t, err)
	return &ApiService{
		log:         bLogger.NewHelper(bLogger.NopLogger()),
		repo:        data.NewApiRepoForTest(entClient),
		authorizer:  authz,
		routePolicy: registry,
	}
}

// TestApiServiceSqlite_InitSeedsApiTableFromOpenAPI 同步登记路由并校验重复初始化。 / Sync registered routes and verify repeat initialization.
// 内嵌文档补充元信息，列表返回全部登记资源。 / Embedded metadata enriches registered resources returned by List.
func TestApiServiceSqlite_InitSeedsApiTableFromOpenAPI(t *testing.T) {
	entClient := enttest.NewEntClientForTest(t)
	svc := newApiServiceForTest(t, entClient)
	ctx := enttest.NewSystemViewerCtx(context.Background())

	require.NoError(t, svc.init(auth.NewContext(ctx, &authenticationV1.UserTokenPayload{})))

	cnt, err := entClient.Client().Api.Query().Count(ctx)
	require.NoError(t, err)
	require.Greater(t, cnt, 0, "init() 后 api 表应从 OpenAPI 文档同步出接口资源")

	listResp, err := svc.List(ctx, &paginationV1.PagingRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(cnt), listResp.Total, "List 应统计全部已同步行")
	require.Len(t, listResp.Items, cnt, "List 应返回全部已同步行")

	// 再次同步不产生重复资源。 / Repeated synchronization must not duplicate resources.
	require.NoError(t, svc.init(auth.NewContext(ctx, &authenticationV1.UserTokenPayload{})))
	cnt2, err := entClient.Client().Api.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, cnt, cnt2, "非空表上重复 init() 不应追加或重置行")
}

// M0-03: 调试路由必须使用已校验的 REST 和 SSE 清单。 / Debug inventory must match the validated REST and SSE inventory.
func TestApiServiceSqlite_GetWalkRouteData(t *testing.T) {
	entClient := enttest.NewEntClientForTest(t)
	svc := newApiServiceForTest(t, entClient)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	svc.RegisterRoutePolicy(nil)
	_, err := svc.GetWalkRouteData(ctx, &emptypb.Empty{})
	require.Error(t, err)
	registry, err := routepolicy.New([]routepolicy.Route{
		{Path: "/api/admin/v1/users", Method: "GET", Operation: "test/users/List", Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Path: "/events", Method: "GET", Operation: "test/events/Subscribe", Permission: "sys:access_backend", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	svc.RegisterRoutePolicy(registry)
	resp, err := svc.GetWalkRouteData(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, uint64(2), resp.GetTotal())
	paths := make([]string, 0, len(resp.Items))
	for _, item := range resp.Items {
		paths = append(paths, item.GetPath())
		require.Equal(t, permissionV1.Api_ON, item.GetStatus())
	}
	require.ElementsMatch(t, []string{"/api/admin/v1/users", "/events"}, paths)
}

// TestApiServiceSqlite_CreateGetUpdateDelete 验证服务层 CRUD：
// 创建（含 scope/business_module 枚举转换与操作人盖章）、按主键查询的命中/未命中、
// 单字段掩码更新、删除归零。
func TestApiServiceSqlite_CreateGetUpdateDelete(t *testing.T) {
	entClient := enttest.NewEntClientForTest(t)
	svc := newApiServiceForTest(t, entClient)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	opCtx := auth.NewContext(ctx, &authenticationV1.UserTokenPayload{UserId: 7})

	_, err := svc.Create(opCtx, &permissionV1.CreateApiRequest{
		Data: &permissionV1.Api{
			Path:              trans.Ptr("/svc/test-path"),
			Method:            trans.Ptr("GET"),
			Operation:         trans.Ptr("SvcTestOperation"),
			Module:            trans.Ptr("svc"),
			ModuleDescription: trans.Ptr("服务层测试模块"),
			Description:       trans.Ptr("服务层创建的接口描述"),
			Scope:             permissionV1.Api_ADMIN.Enum(),
			BusinessModule:    identityV1.Module_DASHBOARD.Enum(),
		},
	})
	require.NoError(t, err, "服务层 Create 应成功")

	rows, err := entClient.Client().Api.Query().All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1, "api 表应落库 1 条记录")
	require.Equal(t, "/svc/test-path", *rows[0].Path, "path 应按请求落库")
	require.Equal(t, "GET", *rows[0].Method, "method 应按请求落库")
	require.Equal(t, "SvcTestOperation", *rows[0].Operation, "operation 应按请求落库")
	require.Equal(t, "svc", *rows[0].Module, "module 应按请求落库")
	require.Equal(t, "服务层测试模块", *rows[0].ModuleDescription, "module_description 应按请求落库")
	require.Equal(t, "服务层创建的接口描述", *rows[0].Description, "description 应按请求落库")
	require.Equal(t, entApi.ScopeAdmin, *rows[0].Scope, "scope 应经转换器落库为 ADMIN")
	require.Equal(t, entApi.BusinessModuleDashboard, *rows[0].BusinessModule, "business_module 应经转换器落库为 DASHBOARD")
	require.NotNil(t, rows[0].CreatedBy, "created_by 应被服务层盖入操作人 ID")
	require.Equal(t, uint32(7), *rows[0].CreatedBy, "created_by 应等于令牌声明中的操作人 ID")

	got, err := svc.Get(ctx, &permissionV1.GetApiRequest{
		QueryBy: &permissionV1.GetApiRequest_Id{Id: rows[0].ID},
	})
	require.NoError(t, err, "按已存在主键查询应命中")
	require.Equal(t, "/svc/test-path", got.GetPath(), "命中记录的 path 应与写入一致")

	_, err = svc.Get(ctx, &permissionV1.GetApiRequest{
		QueryBy: &permissionV1.GetApiRequest_Id{Id: 9999999},
	})
	require.Error(t, err, "按不存在主键查询应返回错误")

	_, err = svc.Update(opCtx, &permissionV1.UpdateApiRequest{
		Id:         rows[0].ID,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"description"}},
		Data:       &permissionV1.Api{Description: trans.Ptr("更新后的接口描述")},
	})
	require.NoError(t, err, "单字段掩码更新应成功")

	after, err := entClient.Client().Api.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, "更新后的接口描述", *after.Description, "掩码内字段 description 应被更新")
	require.Equal(t, "/svc/test-path", *after.Path, "掩码外字段 path 应保持原值")

	_, err = svc.Delete(ctx, &permissionV1.DeleteApiRequest{
		QueryBy: &permissionV1.DeleteApiRequest_Id{Id: after.ID},
	})
	require.NoError(t, err, "删除已存在记录应成功")

	cnt, err := entClient.Client().Api.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, cnt, "删除后 api 表计数应归零")
}
