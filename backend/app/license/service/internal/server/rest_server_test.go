package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-kratos/kratos/v2/middleware"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	licensev1 "cdn-go/api/gen/go/license/admin/service/v1"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/routepolicy"
)

func licenseConfig() *conf.Bootstrap {
	return &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Network: "tcp", Addr: "127.0.0.1:0", EnablePprof: true, EnableSwagger: true}}}
}

// M0-06 / R-AUTH-06：健康公开，其他真实请求统一拒绝，不能回退到全局 mux。 / Health is public; other HTTP requests must not reach the global mux.
func TestM006HealthHTTPAndIsolation(t *testing.T) {
	global := http.DefaultServeMux
	http.DefaultServeMux = http.NewServeMux()
	t.Cleanup(func() { http.DefaultServeMux = global })
	http.DefaultServeMux.HandleFunc("/global-only", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	cfg := licenseConfig()
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, cfg, bLogger.NopLogger())
	server, err := NewRestServer(ctx, service.NewHealthService())
	require.NoError(t, err)
	require.True(t, cfg.Server.Rest.EnablePprof, "constructing a safe transport must not mutate shared configuration")
	actual := httptest.NewServer(server)
	defer actual.Close()
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/healthz", 200}, {http.MethodPost, "/healthz", 405}, {http.MethodGet, "/docs", 404}, {http.MethodGet, "/docs/openapi.yaml", 404}, {http.MethodGet, "/debug/pprof", 404}, {http.MethodGet, "/debug/pprof/goroutine", 404}, {http.MethodGet, "/global-only", 404}, {http.MethodGet, "/api/admin/v1/users", 404}, {http.MethodPost, "/api/admin/v1/login", 404}, {http.MethodPost, "/license/client/v1/activate", 404},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			request, err := http.NewRequestWithContext(context.Background(), test.method, actual.URL+test.path, nil)
			require.NoError(t, err)
			response, err := actual.Client().Do(request)
			require.NoError(t, err)
			defer func() { require.NoError(t, response.Body.Close()) }()
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, test.status, response.StatusCode)
			require.Contains(t, response.Header.Get("Content-Type"), "application/json")
			if test.status == http.StatusOK {
				require.JSONEq(t, `{"status":"ok"}`, string(body))
				return
			}
			var payload map[string]any
			require.NoError(t, json.Unmarshal(body, &payload))
			require.Equal(t, float64(test.status), payload["code"])
			require.NotEmpty(t, payload["reason"])
			require.NotEmpty(t, payload["message"])
			require.Equal(t, map[string]any{}, payload["metadata"])
		})
	}
	registry, err := newRouteRegistry()
	require.NoError(t, err)
	route, ok := registry.Lookup(http.MethodGet, "/healthz")
	require.True(t, ok)
	require.True(t, route.Public)
	require.Equal(t, routepolicy.PortalPublic, route.Portal)
}

// M0-06 / R-AUTH-06：枚举真实 mux，未声明、无方法或前缀处理器均不能通过门禁。 / Validate the actual mux and reject undeclared, methodless or prefix handlers.
func TestM006ActualRouteInventory(t *testing.T) {
	for name, register := range map[string]func(*kratoshttp.Server, *mux.Router){
		"undeclared": func(server *kratoshttp.Server, _ *mux.Router) {
			server.Route("/").GET("/undeclared", func(kratoshttp.Context) error { return nil })
		},
		"methodless": func(_ *kratoshttp.Server, router *mux.Router) {
			router.HandleFunc("/hidden", func(http.ResponseWriter, *http.Request) {})
		},
		"prefix": func(_ *kratoshttp.Server, router *mux.Router) {
			router.PathPrefix("/hidden/").Methods(http.MethodGet).HandlerFunc(func(http.ResponseWriter, *http.Request) {})
		},
	} {
		t.Run(name, func(t *testing.T) {
			registry, err := newRouteRegistry()
			require.NoError(t, err)
			inventory := routepolicy.NewHTTPRoutes()
			server, err := createRestServer(licenseConfig(), inventory)
			require.NoError(t, err)
			licensev1.RegisterHealthServiceHTTPServer(server, service.NewHealthService())
			require.NoError(t, validateRoutes(registry, inventory))
			router, ok := server.Handler.(*mux.Router)
			require.True(t, ok)
			register(server, router)
			require.Error(t, validateRoutes(registry, inventory))
		})
	}
}

// M0-06：防御性请求闸门不把未声明入口当作公开。 / The request gate never treats undeclared endpoints as public.
func TestM006PublicRouteGate(t *testing.T) {
	registry, err := newRouteRegistry()
	require.NoError(t, err)
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createRestServer(licenseConfig(), inventory, publicRouteMiddleware(registry))
	require.NoError(t, err)
	server.Route("/").GET("/undeclared", func(ctx kratoshttp.Context) error {
		kratoshttp.SetOperation(ctx, "test-only-operation")
		handler := ctx.Middleware(func(context.Context, any) (any, error) { t.Fatal("undeclared handler executed"); return nil, nil })
		_, err := handler(ctx, nil)
		return err
	})
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/undeclared", nil))
	require.Equal(t, http.StatusForbidden, response.Code)
	require.Contains(t, response.Body.String(), "UNDECLARED_ROUTE")
	_, err = publicRouteMiddleware(registry)(middleware.Handler(func(context.Context, any) (any, error) { t.Fatal("missing transport executed"); return nil, nil }))(context.Background(), nil)
	require.Error(t, err)
	_, err = NewRestServer(nil, service.NewHealthService())
	require.Error(t, err)
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, &conf.Bootstrap{}, bLogger.NopLogger())
	_, err = NewRestServer(ctx, service.NewHealthService())
	require.Error(t, err)
}
