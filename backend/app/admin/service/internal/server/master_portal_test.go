package server

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/service"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/routepolicy"
	"context"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// R-AUTH-01/08: real signed/cached tokens, all registered routes, permissive policy engine.
// Even a permissive permission configuration must not cross the portal boundary.
func TestM201EveryRouteRejectsCrossPortalTokens_R_AUTH_08(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, rdb.Close()) })
	cache := data.NewUserTokenCacheForTest(rdb)
	authenticator, err := data.NewAuthenticatorForTest(&conf.Authentication_Jwt{Method: "HS256", Key: "test-only-m201-jwt-signing-key"}, cache)
	require.NoError(t, err)
	bctx := bootstrap.NewContextWithParam(ctx, nil, &conf.Bootstrap{Server: &conf.Server{Sse: &conf.Server_SSE{Network: "tcp", Addr: "127.0.0.1:0", Path: "/events"}}}, bLogger.NopLogger())
	checker := data.NewTokenChecker(bctx, authenticator, authenticationV1.ClientType_admin, portalTestIdentity{})
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	engine := sseAuthorizerFunc{evaluate: func(context.Context, authzEngine.Subject, authzEngine.Action, authzEngine.Resource, authzEngine.Project) (bool, error) {
		return true, nil
	}}
	inventory := routepolicy.NewHTTPRoutes()
	srv, err := createPortalHTTPServer(routePolicyTestConfig(), inventory, routeDeclarationMiddleware(registry), routeAuthorizationMiddleware(registry, checker, nil, engine))
	require.NoError(t, err)
	registerAdminRoutes(srv, RestServices{})
	sse, err := NewSseServer(bctx, service.NewInternalMessageService(bctx, nil, nil, nil, nil), checker, engine, registry)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sse.Stop(context.Background())) })
	require.NoError(t, MountSSE(srv, sse))
	require.NoError(t, MountWebUI(srv, portalTestFiles()))
	actual, err := inventory.Endpoints()
	require.NoError(t, err)
	require.NoError(t, registry.ValidateRoutes(actual))
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	tested := 0
	for _, audience := range []string{appjwt.AudienceAdmin, appjwt.AudienceUser} {
		portal := routepolicy.PortalAdmin
		roles := []string{"super_admin"}
		if audience == appjwt.AudienceUser {
			portal = routepolicy.PortalUser
			roles = []string{"cdn_customer"}
		}
		token, _, err := authenticator.CreateUserToken(appjwt.WithAudience(ctx, audience), appjwt.PortalClientType(appjwt.WithAudience(ctx, audience)), &authenticationV1.UserTokenPayload{UserId: 42, Audience: audience, UserType: appjwt.PortalUserType(audience), SecurityVersion: 1, Roles: roles})
		require.NoError(t, err)
		for _, route := range registry.Routes() {
			if route.Public || route.Portal == portal {
				continue
			}
			t.Run(audience+" "+route.Method+" "+route.Path, func(t *testing.T) {
				target := parameter.ReplaceAllString(route.Path, "42")
				if target == "/events" {
					target += "?stream=42"
				}
				request := httptest.NewRequest(route.Method, target, strings.NewReader(`{}`))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Authorization", "Bearer "+token)
				response := httptest.NewRecorder()
				srv.ServeHTTP(response, request)
				require.Contains(t, []int{401, 403}, response.Code)
			})
			tested++
		}
	}
	require.Greater(t, tested, 150)
}

type portalTestIdentity struct{}

func (portalTestIdentity) ValidateIdentity(context.Context, *authenticationV1.UserTokenPayload) error {
	return nil
}
