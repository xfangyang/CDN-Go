package server

import (
	"cdn-go/pkg/authorizer"
	"context"
	"net/http"
	"net/http/httptest"
	_ "net/http/pprof" // The portal must reject handlers really present on DefaultServeMux.
	"testing"
	"time"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
)

type sseAuthorizerFunc struct {
	authzEngine.Authorizer
	evaluate func(context.Context, authzEngine.Subject, authzEngine.Action, authzEngine.Resource, authzEngine.Project) (bool, error)
}

func (f sseAuthorizerFunc) IsAuthorized(ctx context.Context, subject authzEngine.Subject, action authzEngine.Action, resource authzEngine.Resource, project authzEngine.Project) (bool, error) {
	return f.evaluate(ctx, subject, action, resource, project)
}

func newSSETestServer(t *testing.T) (*SSEServer, *routepolicy.HTTPRoutes) {
	t.Helper()
	return newSSETestServerWithAutoStream(t, true)
}

func newSSETestServerWithAutoStream(t *testing.T, autoStream bool) (*SSEServer, *routepolicy.HTTPRoutes) {
	t.Helper()
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, &conf.Bootstrap{Server: &conf.Server{Sse: &conf.Server_SSE{
		Network: "tcp", Addr: "127.0.0.1:0", Path: "/events", AutoStream: autoStream,
	}}}, bLogger.NopLogger())
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	checker := auth.NewAccessTokenCheckerFromFuncs(func(_ context.Context, token string, skipRedis bool) (bool, *authenticationV1.UserTokenPayload) {
		assert.False(t, skipRedis)
		switch token {
		case "test-only-admin", "test-only-denied", "test-only-engine-error":
			return true, &authenticationV1.UserTokenPayload{UserId: 42, TenantId: trans.Ptr(uint32(0)), Roles: []string{token}}
		default:
			return false, nil
		}
	}, nil)
	engine := sseAuthorizerFunc{evaluate: func(_ context.Context, subject authzEngine.Subject, action authzEngine.Action, resource authzEngine.Resource, project authzEngine.Project) (bool, error) {
		assert.Equal(t, authzEngine.Action("GET"), action)
		assert.Equal(t, authzEngine.Resource("/events"), resource)
		assert.Equal(t, authzEngine.Project("0"), project)
		if subject == "test-only-engine-error" {
			return false, authorizer.ErrUnavailable
		}
		return subject == "test-only-admin", nil
	}}
	inventory := routepolicy.NewHTTPRoutes()
	server, err := NewSseServer(ctx, service.NewInternalMessageService(ctx, nil, nil, nil, nil), checker, engine, registry)
	require.NoError(t, err)
	inventory.Capture(server.Handler)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, server.Stop(ctx))
	})
	return server, inventory
}

// R-AUTH-06 / U-005：拒绝用例经过真实 SSE 路由。 / Rejection cases pass through the real SSE router and handler.
func TestSSE_R_AUTH_06_HeaderPermissionAndOwnStream(t *testing.T) {
	server, inventory := newSSETestServer(t)
	endpoints, err := inventory.Endpoints()
	require.NoError(t, err)
	require.ElementsMatch(t, []routepolicy.Endpoint{{Method: "GET", Path: "/events"}, {Method: "OPTIONS", Path: "/events"}}, endpoints)
	for _, tc := range []struct {
		name, target string
		headers      []string
		status       int
	}{
		{"missing header", "/events?stream=42", nil, http.StatusUnauthorized},
		{"invalid token", "/events?stream=42", []string{"Bearer test-only-invalid"}, http.StatusUnauthorized},
		{"query token", "/events?stream=42&token=test-only-admin", nil, http.StatusUnauthorized},
		{"header and query token", "/events?stream=42&token=test-only-admin", []string{"Bearer test-only-admin"}, http.StatusUnauthorized},
		{"access token parameter", "/events?stream=42&access_token=test-only-admin", []string{"Bearer test-only-admin"}, http.StatusUnauthorized},
		{"duplicate headers", "/events?stream=42", []string{"Bearer test-only-admin", "Bearer test-only-admin"}, http.StatusUnauthorized},
		{"wrong scheme", "/events?stream=42", []string{"Basic test-only-admin"}, http.StatusUnauthorized},
		{"permission missing", "/events?stream=42", []string{"Bearer test-only-denied"}, http.StatusForbidden},
		{"engine unavailable", "/events?stream=42", []string{"Bearer test-only-engine-error"}, http.StatusServiceUnavailable},
		{"another user", "/events?stream=43", []string{"Bearer test-only-admin"}, http.StatusForbidden},
		{"missing stream", "/events", []string{"Bearer test-only-admin"}, http.StatusForbidden},
		{"duplicate streams", "/events?stream=42&stream=43", []string{"Bearer test-only-admin"}, http.StatusForbidden},
		{"global pprof isolated", "/debug/pprof/", nil, http.StatusNotFound},
		{"docs unavailable", "/docs/openapi.yaml", nil, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			for _, header := range tc.headers {
				req.Header.Add("Authorization", header)
			}
			response := httptest.NewRecorder()
			server.Handler.ServeHTTP(response, req)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			// M0-04：SSE 开始前的失败也遵守统一错误体 / Pre-stream failures use the shared error body.
			require.Contains(t, response.Header().Get("Content-Type"), "application/json")
			require.Contains(t, response.Body.String(), `"reason":`)
			require.Contains(t, response.Body.String(), `"metadata":{}`)
			if tc.status == http.StatusServiceUnavailable {
				require.Contains(t, response.Body.String(), `"reason":"AUTHZ_UNAVAILABLE"`)
			}
			if tc.status == http.StatusUnauthorized || tc.status == http.StatusForbidden {
				require.Equal(t, "*", response.Header().Get("Access-Control-Allow-Origin"))
			}
		})
	}
	response := httptest.NewRecorder()
	server.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodOptions, "/events", nil))
	assert.Equal(t, http.StatusNoContent, response.Code)
	response = httptest.NewRecorder()
	server.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/events", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, response.Code)
}

// R-AUTH-06 / U-005：真实网络订阅凭请求头认证且仅访问本人流。 / Real subscriptions authenticate through headers and access only their own stream.
// 启动不得在清单校验后增加隐藏处理器。 / Startup cannot add hidden handlers after inventory validation.
func TestSSE_R_AUTH_06_RealSubscriptionAndStableInventory(t *testing.T) {
	server, inventory := newSSETestServer(t)
	before, err := inventory.Endpoints()
	require.NoError(t, err)
	require.NoError(t, server.Start(context.Background()))
	network := httptest.NewServer(server.Handler)
	t.Cleanup(network.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, network.URL+"/events?stream=42", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer test-only-admin")
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, response.Header.Get("Content-Type"), "text/event-stream")
	after, err := inventory.Endpoints()
	require.NoError(t, err)
	assert.Equal(t, before, after)
	cancel()
	require.NoError(t, response.Body.Close())
	stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Second)
	defer stopCancel()
	require.NoError(t, server.Stop(stopCtx))
}

// R-AUTH-06：公开路由也按真实方法和模板登记。 / Runtime declarations use actual methods and templates, including public routes.
func TestRouteDeclarationMiddleware_R_AUTH_06_RealHTTP(t *testing.T) {
	registry, err := routepolicy.New([]routepolicy.Route{
		{Method: http.MethodGet, Path: "/public", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/private/{id}", Permission: "test:view", Operation: "Get", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
	})
	require.NoError(t, err)
	srv := kratosHTTP.NewServer(kratosHTTP.Middleware(routeDeclarationMiddleware(registry)))
	reached := 0
	handler := func(ctx kratosHTTP.Context) error {
		wrapped := ctx.Middleware(func(context.Context, any) (any, error) { reached++; return map[string]bool{"ok": true}, nil })
		response, err := wrapped(ctx, nil)
		if err != nil {
			return err
		}
		return ctx.Result(http.StatusOK, response)
	}
	r := srv.Route("/")
	r.GET("/public", handler)
	r.GET("/private/{id}", handler)
	r.GET("/undeclared", handler)
	r.POST("/public", handler)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/public", http.StatusOK},
		{http.MethodGet, "/private/42", http.StatusOK},
		{http.MethodGet, "/undeclared", http.StatusForbidden},
		{http.MethodPost, "/public", http.StatusForbidden},
	} {
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, tc.status, response.Code, response.Body.String())

	}
	assert.Equal(t, 2, reached)
	_, err = routeDeclarationMiddleware(registry)(func(context.Context, any) (any, error) { t.Fatal("missing transport reached handler"); return nil, nil })(context.Background(), nil)
	require.Error(t, err)
}

// R-AUTH-06 / U-005：门户兜底不转发全局路由。 / Portal fallback never serves handlers from the process-global mux.
func TestPortal_R_AUTH_06_DefaultMuxIsolation(t *testing.T) {
	global := httptest.NewRecorder()
	http.DefaultServeMux.ServeHTTP(global, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))
	require.Equal(t, http.StatusOK, global.Code, "test requires a real global pprof handler")
	inventory := routepolicy.NewHTTPRoutes()
	srv, err := createPortalHTTPServer(routePolicyTestConfig(), inventory)
	require.NoError(t, err)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodHead} {
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, httptest.NewRequest(method, "/debug/pprof/", nil))
		assert.Equal(t, http.StatusNotFound, response.Code)
	}
}

// M0-04：允许关闭自动建流，缺失流和非流连接仍返回 JSON 错误 / Missing streams and unsupported writers keep the JSON error contract.
func TestM004SSETransportErrors(t *testing.T) {
	for _, autoStream := range []bool{false, true} {
		server, _ := newSSETestServerWithAutoStream(t, autoStream)
		request := httptest.NewRequest(http.MethodGet, "/events?stream=42", nil)
		request.Header.Set("Authorization", "Bearer test-only-admin")
		response := httptest.NewRecorder()
		var writer http.ResponseWriter = response
		if autoStream {
			writer = struct{ http.ResponseWriter }{response}
		}
		server.Handler.ServeHTTP(writer, request)
		require.Equal(t, http.StatusInternalServerError, response.Code)
		require.Contains(t, response.Header().Get("Content-Type"), "application/json")
		require.JSONEq(t, `{"code":500,"reason":"INTERNAL_SERVER_ERROR","message":"服务内部错误","metadata":{}}`, response.Body.String())
	}
}
