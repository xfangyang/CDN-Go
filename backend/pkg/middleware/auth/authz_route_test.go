package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	authzMw "github.com/tx7do/kratos-authz/middleware"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/pkg/authorizer"
)

type routeTestPolicyProvider struct{}

func (routeTestPolicyProvider) ProvideModels(string) authorizer.ModelDataMap { return nil }
func (routeTestPolicyProvider) ProvidePolicies(context.Context) (authorizer.PermissionDataMap, error) {
	return authorizer.PermissionDataMap{"platform:viewer": {
		{Path: "/api/admin/v1/apis/{id}", Method: "GET", Domain: "0"},
	}}, nil
}

// R-AUTH-06：按真实模板授权，参数权限不能覆盖固定路径。 / Authorize matched templates without granting static sibling routes.
func TestServer_R_AUTH_06_ParameterizedRouteUsesExactPolicy(t *testing.T) {
	ctx := bootstrap.NewContextWithParam(context.Background(), nil,
		&conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}}, bLogger.NopLogger())
	manager, err := authorizer.NewAuthorizer(ctx, routeTestPolicyProvider{})
	require.NoError(t, err)
	require.NoError(t, manager.ResetPolicies(context.Background()))
	payload := &authenticationV1.UserTokenPayload{UserId: 42, TenantId: trans.Ptr(uint32(0)), Roles: []string{"platform:viewer"}}
	srv := kratoshttp.NewServer(kratoshttp.Middleware(Server(validChecker(payload)), authzMw.Server(manager.Engine())))
	reached := 0
	handler := func(ctx kratoshttp.Context) error {
		wrapped := ctx.Middleware(func(c context.Context, _ interface{}) (interface{}, error) {
			claims, ok := authzMw.FromContext(c)
			require.True(t, ok)
			require.Equal(t, "/api/admin/v1/apis/{id}", string(*claims.Resource))
			require.NotNil(t, claims.Project)
			require.Equal(t, "0", string(*claims.Project))
			reached++
			return map[string]bool{"ok": true}, nil
		})
		response, err := wrapped(ctx, nil)
		if err != nil {
			return err
		}
		return ctx.Result(http.StatusOK, response)
	}
	routes := srv.Route("/")
	// 先注册固定路径，避免被参数路由匹配。 / Register the static route first so the parameter route cannot consume it.
	routes.GET("/api/admin/v1/apis/walk-route", handler)
	routes.GET("/api/admin/v1/apis/{id}", handler)
	routes.POST("/api/admin/v1/apis/{id}", handler)
	for _, tc := range []struct {
		name, method, path string
		authenticated      bool
		status             int
	}{
		{"parameterized authorized", http.MethodGet, "/api/admin/v1/apis/42", true, http.StatusOK},
		{"sibling requires own grant", http.MethodGet, "/api/admin/v1/apis/walk-route", true, http.StatusForbidden},
		{"other method denied", http.MethodPost, "/api/admin/v1/apis/42", true, http.StatusForbidden},
		{"anonymous denied", http.MethodGet, "/api/admin/v1/apis/42", false, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.authenticated {
				request.Header.Set("Authorization", "Bearer test-only-access-token")
			}
			response := httptest.NewRecorder()
			srv.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, response.Body.String())
		})
	}
	require.Equal(t, 1, reached)
}
