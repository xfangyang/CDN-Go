package server

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/routepolicy"
	"context"
	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

type m206Checker struct {
	calls  int
	denied bool
}

func (c *m206Checker) CheckWrite(context.Context) error {
	c.calls++
	if c.denied {
		return biz.LicenseDenied()
	}
	return nil
}

// R-LIC-05: all real master operations, including public writes, have reviewed intent.
func TestM206CompleteRouteLicenseActions_R_LIC_05(t *testing.T) {
	r, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	for _, route := range r.Routes() {
		require.NotEmpty(t, route.License, route.Path)
		if route.Operation == "" {
			require.Equal(t, routepolicy.LicenseRead, route.License)
		}
	}
	for _, ep := range []routepolicy.Endpoint{{Method: "POST", Path: "/api/user/v1/register"}, {Method: "POST", Path: "/api/admin/v1/file/upload"}, {Method: "PUT", Path: "/api/admin/v1/me"}, {Method: "POST", Path: "/api/user/v1/me/email"}, {Method: "POST", Path: "/api/user/v1/messages/read-all"}} {
		route, ok := r.Lookup(ep.Method, ep.Path)
		require.True(t, ok)
		require.Equal(t, routepolicy.LicenseBusiness, route.License)
	}
	for _, ep := range []routepolicy.Endpoint{{Method: "POST", Path: "/api/user/v1/login"}, {Method: "POST", Path: "/api/admin/v1/me/password"}, {Method: "POST", Path: "/api/user/v1/reset-password"}, {Method: "POST", Path: "/api/admin/v1/initial-password"}} {
		route, ok := r.Lookup(ep.Method, ep.Path)
		require.True(t, ok)
		require.Equal(t, routepolicy.LicenseSecurity, route.License)
	}
}
func TestM206HTTPGuardUsesIntentAndConcretePaths_R_LIC_05(t *testing.T) {
	routes := []routepolicy.Route{
		{Method: "GET", Path: "/write/{id}", Operation: "test/Write", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/read", Operation: "test/Read", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/security", Operation: "test/Security", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseSecurity},
		{Method: "POST", Path: "/recovery", Operation: "test/Recovery", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRecovery},
	}
	registry, err := routepolicy.New(routes)
	require.NoError(t, err)
	checker := &m206Checker{denied: true}
	srv := kratosHTTP.NewServer(kratosHTTP.Middleware(routeDeclarationMiddleware(registry), LicenseMiddleware(registry, checker)))
	for _, route := range routes {
		handler := func(ctx kratosHTTP.Context) error {
			kratosHTTP.SetOperation(ctx, route.Operation)
			wrapped := ctx.Middleware(func(ctx context.Context, _ any) (any, error) {
				require.Equal(t, route.License, biz.LicenseAction(ctx))
				return map[string]bool{"ok": true}, nil
			})
			out, e := wrapped(ctx, nil)
			if e != nil {
				return e
			}
			return ctx.Result(200, out)
		}
		srv.Route("/").Handle(route.Method, route.Path, handler)
	}
	for _, row := range []struct {
		method, path string
		status       int
	}{{"GET", "/write/42", 403}, {"POST", "/read", 200}, {"POST", "/security", 200}, {"POST", "/recovery", 200}} {
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, httptest.NewRequest(row.method, row.path, nil))
		require.Equal(t, row.status, response.Code, response.Body.String())
	}
	require.Equal(t, 1, checker.calls)
	checker.denied = false
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/write/42", nil))
	require.Equal(t, 200, response.Code)
}
