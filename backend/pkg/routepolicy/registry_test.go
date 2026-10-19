package routepolicy

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func protectedRoute() Route {
	return Route{Method: http.MethodGet, Path: "/api/admin/v1/users/{id}", Operation: "/admin.service.v1.UserService/Get", Permission: "user:view", Portal: PortalAdmin, License: LicenseRead}
}

// R-AUTH-06：登记本身必须完整，不能通过空值、重复或拼写错误隐式放行。 / Reject incomplete, duplicate or invalid declarations.
func TestRegistry_R_AUTH_06_InvalidDeclarations(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Route)
		want   string
	}{
		{"missing portal", func(r *Route) { r.Portal = "" }, "invalid portal"},
		{"invalid portal", func(r *Route) { r.Portal = "administrator" }, "invalid portal"},
		{"missing permission", func(r *Route) { r.Permission = "" }, "requires operation and permission"},
		{"blank permission", func(r *Route) { r.Permission = " " }, "requires operation and permission"},
		{"missing operation", func(r *Route) { r.Operation = "" }, "requires operation and permission"},
		{"missing method", func(r *Route) { r.Method = "" }, "invalid method"},
		{"lowercase method", func(r *Route) { r.Method = "get" }, "invalid method"},
		{"wildcard method", func(r *Route) { r.Method = "*" }, "invalid method"},
		{"missing path", func(r *Route) { r.Path = "" }, "invalid path"},
		{"relative path", func(r *Route) { r.Path = "users" }, "invalid path"},
		{"query path", func(r *Route) { r.Path = "/users?all=true" }, "invalid path"},
		{"public permission conflict", func(r *Route) { r.Public = true }, "also declares a permission"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route := protectedRoute()
			tt.change(&route)
			registry, err := New([]Route{route})
			require.Nil(t, registry)
			require.ErrorContains(t, err, tt.want)
		})
	}
	route := protectedRoute()
	registry, err := New([]Route{route, route})
	require.Nil(t, registry)
	require.ErrorContains(t, err, "duplicate route declaration")
}

// R-AUTH-06：五类门户均需显式声明；公开与门户是独立属性。 / Require explicit portals independently of public access.
func TestRegistry_R_AUTH_06_ExplicitPortalAndPublic(t *testing.T) {
	for _, portal := range []Portal{PortalAdmin, PortalUser, PortalOpen, PortalAgent, PortalPublic} {
		route := protectedRoute()
		route.Portal = portal
		registry, err := New([]Route{route})
		require.NoError(t, err)
		got, ok := registry.Lookup(route.Method, route.Path)
		require.True(t, ok)
		require.Equal(t, route, got)
	}
	public := Route{Method: http.MethodPost, Path: "/api/admin/v1/login", Public: true, Portal: PortalAdmin, License: LicenseRead}
	registry, err := New([]Route{public})
	require.NoError(t, err)
	got, ok := registry.Lookup(public.Method, public.Path)
	require.True(t, ok)
	require.True(t, got.Public)
	_, ok = registry.Lookup(http.MethodGet, public.Path)
	require.False(t, ok)
	_, ok = registry.Lookup(http.MethodPost, public.Path+"/extra")
	require.False(t, ok)
}

// R-AUTH-06：注册表不可由调用者修改；未知路径和 nil 登记一律不命中。 / Preserve immutability and deny unknown or missing declarations.
func TestRegistry_R_AUTH_06_ImmutableAndExactLookup(t *testing.T) {
	route := protectedRoute()
	input := []Route{route}
	registry, err := New(input)
	require.NoError(t, err)
	input[0].Public = true
	output := registry.Routes()
	output[0].Permission = "changed"
	got, ok := registry.Lookup(route.Method, route.Path)
	require.True(t, ok)
	require.Equal(t, route, got)
	require.Equal(t, []Route{route}, registry.Routes())
	_, ok = registry.Lookup(route.Method, "/api/admin/v1/users/42")
	require.False(t, ok, "lookup requires the router's template, not a concrete URL")
	var missing *Registry
	_, ok = missing.Lookup(route.Method, route.Path)
	require.False(t, ok)
	require.Nil(t, missing.Routes())
	require.ErrorContains(t, missing.ValidateRoutes(nil), "registry is nil")
}

// R-AUTH-06：双向核对既拒绝新路由遗漏，也拒绝移除路由后留下的声明。 / Detect both undeclared routes and stale policies.
func TestRegistry_R_AUTH_06_ActualRoutesMatchBothDirections(t *testing.T) {
	route := protectedRoute()
	registry, err := New([]Route{route})
	require.NoError(t, err)
	endpoint := Endpoint{Method: route.Method, Path: route.Path}
	require.NoError(t, registry.ValidateRoutes([]Endpoint{endpoint}))
	require.ErrorContains(t, registry.ValidateRoutes(nil), "declared route is not registered")
	require.ErrorContains(t, registry.ValidateRoutes([]Endpoint{endpoint, {Method: http.MethodPost, Path: "/new"}}), "undeclared actual route")
	require.ErrorContains(t, registry.ValidateRoutes([]Endpoint{endpoint, endpoint}), "duplicate actual route")
	require.ErrorContains(t, registry.ValidateRoutes([]Endpoint{{Path: endpoint.Path}}), "invalid method")
}
