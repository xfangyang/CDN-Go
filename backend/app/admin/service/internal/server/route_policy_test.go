package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"
	"cdn-go/pkg/utils/converter"
)

// R-AUTH-06：测试使用与启动相同的生产注册函数，不复制注册服务清单。 / Test the shared production registration function.
func TestRoutePolicy_R_AUTH_06_ActualAdminRoutes(t *testing.T) {
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createPortalHTTPServer(routePolicyTestConfig(), inventory)
	require.NoError(t, err)
	registerAdminRoutes(server, RestServices{})
	require.NoError(t, MountWebUI(server, portalTestFiles()))
	actual, err := inventory.Endpoints()
	require.NoError(t, err)
	registry, err := NewRouteRegistry("")
	require.NoError(t, err)
	require.NoError(t, registry.ValidateRoutes(actual))

	// 同一个 RPC 的 additional bindings 也必须逐条登记。 / Declare every additional binding separately.
	for _, endpoint := range []routepolicy.Endpoint{
		{Method: http.MethodGet, Path: "/api/admin/v1/users/{id}"},
		{Method: http.MethodGet, Path: "/api/admin/v1/users/username/{username}"},
		{Method: http.MethodDelete, Path: "/api/admin/v1/users/{id}"},
		{Method: http.MethodDelete, Path: "/api/admin/v1/users/username/{username}"},
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/types/{id}"},
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/types/code/{code}"},
		{Method: http.MethodPost, Path: "/api/admin/v1/file/upload"},
		{Method: http.MethodPut, Path: "/api/admin/v1/file/upload"},
		{Method: http.MethodGet, Path: "/api/admin/v1/file/download"},
		{Method: http.MethodGet, Path: "/api/admin/v1/file/image"},
	} {
		require.Contains(t, actual, endpoint)
	}
	assertDisabledTenantRoutesAbsent(t, actual)

	// 新增真实路由时，不能自动从清单生成一个公开政策来让检查通过。 / New routes must fail until explicitly reviewed and declared.
	server.Route("/").GET("/api/admin/v1/unreviewed", func(kratosHTTP.Context) error { return nil })
	actual, err = inventory.Endpoints()
	require.NoError(t, err)
	require.ErrorContains(t, registry.ValidateRoutes(actual), "undeclared actual route: GET /api/admin/v1/unreviewed")
}

func routePolicyTestConfig() *conf.Bootstrap {
	return &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{
		Cors: &conf.Server_REST_CORS{Origins: []string{"http://localhost:15666"}, Methods: []string{http.MethodGet, http.MethodPost}},
	}}}
}

// R-AUTH-06 / U-005：生产 CORS 包装不能隐藏实际 prefix handler；全局默认 mux 不属于门户。 / Detect hidden handlers and isolate the global default mux.
func TestRoutePolicy_R_AUTH_06_ProductionMuxRejectsHiddenHandlers(t *testing.T) {
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createPortalHTTPServer(routePolicyTestConfig(), inventory)
	require.NoError(t, err)
	server.HandlePrefix("/unreviewed/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	_, err = inventory.Endpoints()
	require.ErrorContains(t, err, "no explicit method")

	// 这些 URI 即使被第三方包注册在 DefaultServeMux，也不能由门户兜底提供。 / Never expose global diagnostic handlers through portal fallbacks.
	for _, path := range []string{"/debug/pprof/", "/docs", "/openapi.yaml"} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, response.Code, path)
	}
}

// M0-03 / R-AUTH-09：从四类已停用服务真实生成的 HTTP 注册集合断言不存在，而非只检查声明表。 / Compare disabled service registrations against the actual portal inventory.
func assertDisabledTenantRoutesAbsent(t *testing.T, actual []routepolicy.Endpoint) {
	t.Helper()
	inventory := routepolicy.NewHTTPRoutes()
	server := kratosHTTP.NewServer(kratosHTTP.Filter(inventory.Capture))
	adminV1.RegisterTenantServiceHTTPServer(server, nil)
	adminV1.RegisterPlanServiceHTTPServer(server, nil)
	adminV1.RegisterPlanQuotaServiceHTTPServer(server, nil)
	adminV1.RegisterPlanModuleServiceHTTPServer(server, nil)
	disabled, err := inventory.Endpoints()
	require.NoError(t, err)
	require.NotEmpty(t, disabled)
	for _, endpoint := range disabled {
		require.NotContains(t, actual, endpoint, "disabled tenant/plan service was registered")
	}
}

// M0-03：保留 GoWind 的权限编码，不按新增 CDN 模块的命名规则改旧接口。 / Preserve existing GoWind permission codes.
func TestRoutePolicy_M0_03_PreservesGoWindPermissionCodes(t *testing.T) {
	registry, err := NewRouteRegistry("")
	require.NoError(t, err)
	codeConverter := converter.NewApiPermissionConverter()
	for _, route := range registry.Routes() {
		if route.Public || !strings.HasPrefix(route.Operation, "/admin.service.v1.") {
			continue
		}
		require.Equal(t, codeConverter.ConvertCodeByPath(route.Method, route.Path), route.Permission, "%s %s", route.Method, route.Path)
		require.Equal(t, routepolicy.PortalAdmin, route.Portal)
	}
}

// R-AUTH-06：公开声明只包括审核过的认证、签名图片及静态门户。 / Limit public routes to reviewed authentication, signed images and static portals.
func TestRoutePolicy_R_AUTH_06_PublicRoutesAreExplicit(t *testing.T) {
	registry, err := NewRouteRegistry("")
	require.NoError(t, err)
	var actual []routepolicy.Endpoint
	for _, route := range registry.Routes() {
		if route.Public {
			actual = append(actual, routepolicy.Endpoint{Method: route.Method, Path: route.Path})
		}
	}
	require.ElementsMatch(t, []routepolicy.Endpoint{
		{Method: http.MethodGet, Path: "/api/user/v1/branding"},
		{Method: http.MethodGet, Path: "/api/admin/v1/branding"},
		{Method: http.MethodGet, Path: "/api/user/v1/registration"},
		{Method: http.MethodPost, Path: "/api/user/v1/registration/code"},
		{Method: http.MethodPost, Path: "/api/user/v1/register"},
		{Method: http.MethodPost, Path: "/api/user/v1/forgot-password"},
		{Method: http.MethodPost, Path: "/api/user/v1/reset-password"},
		{Method: http.MethodPost, Path: "/api/admin/v1/initial-password"},
		{Method: http.MethodPost, Path: "/api/user/v1/login"},
		{Method: http.MethodPost, Path: "/api/user/v1/refresh-token"},
		{Method: http.MethodGet, Path: "/api/user/v1/captcha"},
		{Method: http.MethodPost, Path: "/api/user/v1/mfa/verify"},
		{Method: http.MethodPost, Path: "/api/user/v1/initial-password"},
		{Method: http.MethodPost, Path: "/api/admin/v1/login"},
		{Method: http.MethodPost, Path: "/api/admin/v1/forgot-password"},
		{Method: http.MethodPost, Path: "/api/admin/v1/reset-password-by-code"},
		{Method: http.MethodPost, Path: "/api/admin/v1/refresh-token"},
		{Method: http.MethodGet, Path: "/api/admin/v1/captcha"},
		{Method: http.MethodPost, Path: "/api/admin/v1/captcha/verify"},
		{Method: http.MethodPost, Path: "/api/admin/v1/mfa/verify"},
		{Method: http.MethodPost, Path: "/api/admin/v1/access-keys/token"},
		{Method: http.MethodGet, Path: "/api/admin/v1/file/image"},
		{Method: http.MethodGet, Path: "/admin"},
		{Method: http.MethodHead, Path: "/admin"},
		{Method: http.MethodGet, Path: "/admin/{web_path:.*}"},
		{Method: http.MethodHead, Path: "/admin/{web_path:.*}"},
		{Method: http.MethodGet, Path: "/{web_path:.*}"},
		{Method: http.MethodHead, Path: "/{web_path:.*}"},
	}, actual)
}

// R-AUTH-06 / U-005：SSE 使用已确认的后台访问权限；HTTP 文档和 pprof 不进入门户表。 / Require backend access for SSE and exclude HTTP documentation and profiling.
func TestRoutePolicy_R_AUTH_06_SSEAndNonPortalEntrypoints(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	stream, ok := registry.Lookup(http.MethodGet, "/events")
	require.True(t, ok)
	require.Equal(t, constants.SystemAccessBackendPermissionCode, stream.Permission)
	require.Equal(t, routepolicy.PortalAdmin, stream.Portal)
	require.Equal(t, OperationSSESubscribe, stream.Operation)
	require.False(t, stream.Public)
	preflight, ok := registry.Lookup(http.MethodOptions, "/events")
	require.True(t, ok)
	require.True(t, preflight.Public)
	require.Empty(t, preflight.Permission)
	for _, path := range []string{"/docs", "/openapi.yaml", "/q/swagger-ui/", "/debug/pprof/"} {
		_, ok = registry.Lookup(http.MethodGet, path)
		require.False(t, ok)
	}
	disabled, err := NewRouteRegistry("")
	require.NoError(t, err)
	_, ok = disabled.Lookup(http.MethodGet, "/events")
	require.False(t, ok)
}

// M0-04：真实注册路由全部使用新前缀，旧路径不保留别名 / All actual admin handlers use the API prefix without legacy aliases.
func TestM004ActualAdminPrefixAndErrorBodies(t *testing.T) {
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createPortalHTTPServer(routePolicyTestConfig(), inventory)
	require.NoError(t, err)
	registerAdminRoutes(server, RestServices{})
	actual, err := inventory.Endpoints()
	require.NoError(t, err)
	for _, endpoint := range actual {
		require.True(t, strings.HasPrefix(endpoint.Path, "/api/admin/v1/") || strings.HasPrefix(endpoint.Path, "/api/user/v1/"), endpoint.Path)
	}
	for _, path := range []string{"/admin/v1/users", "/admin/v1/login", "/not-an-api"} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, response.Code)
		require.JSONEq(t, `{"code":404,"reason":"NOT_FOUND","message":"资源不存在","metadata":{}}`, response.Body.String())
	}
	// 错误 JSON 在调用业务前被拒绝 / Invalid JSON is rejected before invoking a service.
	request := httptest.NewRequest(http.MethodPost, "/api/admin/v1/login", strings.NewReader("{"))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), `"reason":"CODEC"`)
	require.Contains(t, response.Body.String(), `"message":"请求参数无效"`)
}
