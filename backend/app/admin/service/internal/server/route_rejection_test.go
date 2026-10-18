package server

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/pkg/authorizer"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	applogging "cdn-go/pkg/middleware/logging"
	"cdn-go/pkg/routepolicy"
	"context"
	"github.com/stretchr/testify/require"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

type emptyRoutePolicies struct{ fail bool }

func (*emptyRoutePolicies) ProvideModels(string) authorizer.ModelDataMap { return nil }
func (p *emptyRoutePolicies) ProvidePolicies(context.Context) (authorizer.PermissionDataMap, error) {
	if p.fail {
		return nil, authorizer.ErrUnavailable
	}
	return nil, nil
}

// M0-R1 / R-AUTH-06：逐条穿过真实注册处理器和生产权限中间件。 / Exercise every protected registered handler through the production gate.
func TestM0R1EveryProtectedRouteRejectsAnonymousAndUnprivileged(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	bctx := bootstrap.NewContextWithParam(context.Background(), nil, &conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}}, bLogger.NopLogger())
	provider := &emptyRoutePolicies{}
	engine, err := authorizer.NewAuthorizer(bctx, provider)
	require.NoError(t, err)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.ResetPolicies(context.Background()))
	checker := auth.NewAccessTokenCheckerFromFuncs(func(ctx context.Context, token string, _ bool) (bool, *authenticationV1.UserTokenPayload) {
		return token == "test-only-unprivileged", &authenticationV1.UserTokenPayload{UserId: 42, Roles: []string{"test:no-permissions"}, Audience: appjwt.PortalAudience(ctx), UserType: appjwt.PortalUserType(appjwt.PortalAudience(ctx)), TokenPurpose: appjwt.PurposeAccess}
	}, nil)
	srv, err := createPortalHTTPServer(routePolicyTestConfig(), routepolicy.NewHTTPRoutes(), routeDeclarationMiddleware(registry), routeAuthorizationMiddleware(registry, checker, nil, engine.Engine()))
	require.NoError(t, err)
	registerAdminRoutes(srv, RestServices{})
	sse, _ := newSSETestServer(t)
	require.NoError(t, MountSSE(srv, sse))
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	for _, route := range registry.Routes() {
		if route.Public {
			continue
		}
		for _, token := range []string{"", "test-only-unprivileged"} {
			t.Run(route.Method+" "+route.Path+" token="+token, func(t *testing.T) {
				target := parameter.ReplaceAllString(route.Path, "42")
				if target == "/events" {
					target += "?stream=42"
					if token != "" {
						token = "test-only-denied"
					}
				}
				request := httptest.NewRequest(route.Method, target, strings.NewReader(`{}`))
				request.Header.Set("Content-Type", "application/json")
				if token != "" {
					request.Header.Set("Authorization", "Bearer "+token)
				}
				response := httptest.NewRecorder()
				srv.ServeHTTP(response, request)
				if token == "" {
					require.Contains(t, []int{401, 403}, response.Code, response.Body.String())
				} else {
					require.Equal(t, 403, response.Code, response.Body.String())
				}
			})
		}
	}
	provider.fail = true
	require.Error(t, engine.ResetPolicies(context.Background()))
	request := httptest.NewRequest("GET", "/api/admin/v1/users", nil)
	request.Header.Set("Authorization", "Bearer test-only-unprivileged")
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, request)
	require.Equal(t, 503, response.Code)
	require.Contains(t, response.Body.String(), `"reason":"AUTHZ_UNAVAILABLE"`)
	route, ok := registry.Lookup("POST", "/api/admin/v1/access-keys/token")
	require.True(t, ok)
	require.Equal(t, routepolicy.PortalOpen, route.Portal)
}

type unreadUploadBody struct{ t *testing.T }

func (b unreadUploadBody) Read([]byte) (int, error) {
	b.t.Error("unauthorized upload consumed request body")
	return 0, io.EOF
}
func (unreadUploadBody) Close() error { return nil }

// M0-R1 / R-AUTH-06：认证及授权失败都不能解析 multipart 或创建临时文件。 / Reject before reading multipart bodies.
func TestM0R1UploadAuthorizationPrecedesBody(t *testing.T) {
	registry, err := NewRouteRegistry("")
	require.NoError(t, err)
	checker := auth.NewAccessTokenCheckerFromFuncs(func(context.Context, string, bool) (bool, *authenticationV1.UserTokenPayload) {
		return true, &authenticationV1.UserTokenPayload{UserId: 42, Roles: []string{"test:no-permissions"}, Audience: appjwt.AudienceAdmin, UserType: appjwt.UserTypeAdmin, TokenPurpose: appjwt.PurposeAccess}
	}, nil)
	engine := sseAuthorizerFunc{evaluate: func(context.Context, authzEngine.Subject, authzEngine.Action, authzEngine.Resource, authzEngine.Project) (bool, error) {
		return false, nil
	}}
	srv, err := createPortalHTTPServer(routePolicyTestConfig(), routepolicy.NewHTTPRoutes(), applogging.Server(), routeDeclarationMiddleware(registry), routeAuthorizationMiddleware(registry, checker, nil, engine))
	require.NoError(t, err)
	registerFileTransferServiceHandler(srv, new(fileTransferStub))
	for _, method := range []string{"POST", "PUT"} {
		for _, token := range []string{"", "test-only-unprivileged"} {
			request := httptest.NewRequest(method, "/api/admin/v1/file/upload", nil)
			request.Body = unreadUploadBody{t: t}
			request.Header.Set("Content-Type", "multipart/form-data; boundary=test-only-boundary")
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			response := httptest.NewRecorder()
			srv.ServeHTTP(response, request)
			expected := http.StatusUnauthorized
			if token != "" {
				expected = http.StatusForbidden
			}
			require.Equal(t, expected, response.Code, response.Body.String())
			require.Nil(t, request.MultipartForm)
		}
	}
}
