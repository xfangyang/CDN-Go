package routepolicy

import (
	"net/http"
	"testing"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func emptyHTTPHandler(http.ResponseWriter, *http.Request) {}

// R-AUTH-06 / U-005：必须拒绝框架 WalkRoute 看不到的实际无方法处理器。 / Reject handlers omitted by framework route enumeration.
func TestHTTPRoutes_R_AUTH_06_RejectsHandlersSkippedByKratos(t *testing.T) {
	tests := []struct {
		name     string
		register func(*kratosHTTP.Server)
	}{
		{"handler", func(s *kratosHTTP.Server) { s.Handle("/hidden", http.HandlerFunc(emptyHTTPHandler)) }},
		{"handler function", func(s *kratosHTTP.Server) { s.HandleFunc("/hidden", emptyHTTPHandler) }},
		{"prefix handler", func(s *kratosHTTP.Server) { s.HandlePrefix("/hidden/", http.HandlerFunc(emptyHTTPHandler)) }},
		{"header handler", func(s *kratosHTTP.Server) { s.HandleHeader("X-Hidden", "yes", emptyHTTPHandler) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inventory := NewHTTPRoutes()
			server := kratosHTTP.NewServer(kratosHTTP.Filter(inventory.Capture))
			tt.register(server)
			walked := 0
			require.NoError(t, server.WalkRoute(func(kratosHTTP.RouteInfo) error { walked++; return nil }))
			require.Zero(t, walked, "fixture must reproduce the framework's enumeration gap")
			endpoints, err := inventory.Endpoints()
			require.Error(t, err)
			require.Nil(t, endpoints)
		})
	}
}

// R-AUTH-06：捕获内层 mux 后，即使外面存在 CORS 等闭包也不能丢失路由。 / Preserve inventory visibility through outer filters.
func TestHTTPRoutes_R_AUTH_06_ExactRoutesInsideFilters(t *testing.T) {
	inventory := NewHTTPRoutes()
	wrapper := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
	}
	server := kratosHTTP.NewServer(kratosHTTP.Filter(wrapper, inventory.Capture))
	server.Route("/api/admin/v1").GET("/users/{id}", func(kratosHTTP.Context) error { return nil })
	server.Route("/api/admin/v1").PUT("/users/{id}", func(kratosHTTP.Context) error { return nil })
	endpoints, err := inventory.Endpoints()
	require.NoError(t, err)
	require.Equal(t, []Endpoint{{Method: http.MethodGet, Path: "/api/admin/v1/users/{id}"}, {Method: http.MethodPut, Path: "/api/admin/v1/users/{id}"}}, endpoints)
}

// R-AUTH-06：捕获缺失、错序或重用时不能把空清单当作成功。 / Fail when capture is missing, misplaced or reused.
func TestHTTPRoutes_R_AUTH_06_RequiresActualRouter(t *testing.T) {
	inventory := NewHTTPRoutes()
	_, err := inventory.Endpoints()
	require.ErrorContains(t, err, "not captured")
	inventory.Capture(http.HandlerFunc(emptyHTTPHandler))
	_, err = inventory.Endpoints()
	require.ErrorContains(t, err, "requires the actual mux router")
	inventory = NewHTTPRoutes()
	inventory.Capture(mux.NewRouter())
	inventory.Capture(mux.NewRouter())
	_, err = inventory.Endpoints()
	require.ErrorContains(t, err, "more than once")
	var missing *HTTPRoutes
	_, err = missing.Endpoints()
	require.ErrorContains(t, err, "inventory is nil")
}

// R-AUTH-06：前缀即使指定方法也不是精确路由模板，禁止用一条登记覆盖任意路径。 / Reject broad prefixes even when their method is explicit.
func TestHTTPRoutes_R_AUTH_06_RejectsMethodPrefixAndWalksSubrouters(t *testing.T) {
	for _, prefix := range []string{"/hidden/", "/hidden$"} {
		inventory := NewHTTPRoutes()
		router := mux.NewRouter()
		inventory.Capture(router)
		router.PathPrefix(prefix).Methods(http.MethodGet).HandlerFunc(emptyHTTPHandler)
		_, err := inventory.Endpoints()
		require.ErrorContains(t, err, "prefix route")
	}

	inventory := NewHTTPRoutes()
	router := mux.NewRouter()
	inventory.Capture(router)
	router.PathPrefix("/admin").Subrouter().HandleFunc("/users", emptyHTTPHandler).Methods(http.MethodGet)
	endpoints, err := inventory.Endpoints()
	require.NoError(t, err)
	require.Equal(t, []Endpoint{{Method: http.MethodGet, Path: "/admin/users"}}, endpoints)
}
