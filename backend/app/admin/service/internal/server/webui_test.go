package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"

	"cdn-go/pkg/routepolicy"
)

func portalTestFiles() fstest.MapFS {
	return fstest.MapFS{
		"web/admin/index.html":    {Data: []byte("<!doctype html><title>admin portal</title>")},
		"web/admin/assets/a.js":   {Data: []byte("export const admin = true;")},
		"web/user/index.html":     {Data: []byte("<!doctype html><title>user portal</title>")},
		"web/user/assets/user.js": {Data: []byte("export const user = true;")},
	}
}

// M0-08 / R-AUTH-06：在真实 mux 中隔离两个门户并保留 API 方法错误。 / Isolate both portals on the actual mux while preserving API method errors.
func TestM008MasterWebPortals(t *testing.T) {
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createPortalHTTPServer(routePolicyTestConfig(), inventory)
	require.NoError(t, err)
	registerAdminRoutes(server, RestServices{})
	// 任意配置的 SSE 路径也不能被静态方法回退吞掉。 / Configurable SSE paths must also retain method errors.
	server.Route("/").GET("/custom-stream", func(ctx kratoshttp.Context) error { return ctx.String(http.StatusOK, "stream") })
	require.NoError(t, MountWebUI(server, portalTestFiles()))
	for _, test := range []struct {
		method, path, content string
		status                int
	}{
		{http.MethodGet, "/admin/", "admin portal", 200}, {http.MethodGet, "/admin/auth/login", "admin portal", 200},
		{http.MethodGet, "/", "user portal", 200}, {http.MethodGet, "/about", "user portal", 200},
		{http.MethodGet, "/admin/assets/a.js", "export const admin", 200}, {http.MethodHead, "/admin/assets/a.js", "", 200},
		{http.MethodGet, "/assets/user.js", "export const user", 200}, {http.MethodGet, "/admin/assets/user.js", "NOT_FOUND", 404},
		{http.MethodGet, "/assets/a.js", "NOT_FOUND", 404}, {http.MethodGet, "/admin/assets/missing.js", "NOT_FOUND", 404},
		{http.MethodGet, "/admin/api/missing", "NOT_FOUND", 404}, {http.MethodGet, "/api/admin/v1/missing", "NOT_FOUND", 404},
		{http.MethodPost, "/api/admin/v1/missing", "NOT_FOUND", 404}, {http.MethodGet, "/api/admin/v1/login", "METHOD_NOT_ALLOWED", 405},
		{http.MethodHead, "/api/admin/v1/users", "METHOD_NOT_ALLOWED", 405}, {http.MethodHead, "/custom-stream", "METHOD_NOT_ALLOWED", 405},
		{http.MethodGet, "/admin/v1/users", "NOT_FOUND", 404}, {http.MethodGet, "/docs", "NOT_FOUND", 404},
		{http.MethodGet, "/debug/pprof/", "NOT_FOUND", 404}, {http.MethodGet, "/healthz/extra", "NOT_FOUND", 404},
		{http.MethodGet, "/admin/../about", "NOT_FOUND", 404}, {http.MethodGet, "/admin/%2e%2e/about", "NOT_FOUND", 404},
		{http.MethodGet, "/admin%2fassets/a.js", "NOT_FOUND", 404}, {http.MethodGet, "/admin/%5c../about", "NOT_FOUND", 404},
		{http.MethodGet, "/admin//about", "NOT_FOUND", 404},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.path, nil)
			request.Header.Set("Accept", "text/html")
			response := httptest.NewRecorder()
			server.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code)
			require.Contains(t, response.Body.String(), test.content)
			if test.status >= 400 {
				require.Contains(t, response.Header().Get("Content-Type"), "application/json")
			}
		})
	}
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin?language=zh", nil))
	require.Equal(t, http.StatusPermanentRedirect, response.Code)
	require.Equal(t, "/admin/?language=zh", response.Header().Get("Location"))
}

// M0-08：静态文件缺失阻止启动，已声明的门户仍需真实挂载。 / Missing build files block startup and declarations require actual mounts.
func TestM008MasterMissingBuild(t *testing.T) {
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createPortalHTTPServer(routePolicyTestConfig(), inventory)
	require.NoError(t, err)
	registerAdminRoutes(server, RestServices{})
	registry, err := NewRouteRegistry("")
	require.NoError(t, err)
	actual, err := inventory.Endpoints()
	require.NoError(t, err)
	require.Error(t, registry.ValidateRoutes(actual))
	require.ErrorContains(t, MountWebUI(server, fstest.MapFS{}), "not built")
	require.NoError(t, MountWebUI(server, portalTestFiles()))
	actual, err = inventory.Endpoints()
	require.NoError(t, err)
	require.NoError(t, registry.ValidateRoutes(actual))
	for _, item := range webRoutePolicies() {
		route, ok := registry.Lookup(item.Method, item.Path)
		require.True(t, ok)
		require.True(t, route.Public)
		require.Equal(t, item.Portal, route.Portal)
	}
}
