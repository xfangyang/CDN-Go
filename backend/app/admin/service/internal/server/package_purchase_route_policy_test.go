package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/constants"
	idempotencyHeader "cdn-go/pkg/middleware/idempotency"
	"cdn-go/pkg/routepolicy"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
)

// R-AUTH-06 and R-FIN-04/05: purchasing, assignment, and renewal use their
// respective portal, grants, and write guards.
func TestM506PackagePurchasePermissions(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	grants, err := biz.BuiltinRolePermissions(registry)
	require.NoError(t, err)

	for _, path := range []string{"/api/admin/v1/user-packages/assign", "/api/admin/v1/user-packages/{id}/extend"} {
		route, found := registry.Lookup(http.MethodPost, path)
		require.True(t, found, path)
		require.Equal(t, routepolicy.PortalAdmin, route.Portal)
		require.Equal(t, routepolicy.LicenseBusiness, route.License)
		require.Equal(t, "cdn:user-package:manage", route.Permission)
		require.Contains(t, grants[constants.OperatorRoleCode], route.Permission)
		for _, code := range []string{constants.FinanceRoleCode, constants.ViewerRoleCode, constants.CustomerRoleCode} {
			require.NotContains(t, grants[code], route.Permission)
		}
	}
	for path, mode := range map[string]routepolicy.LicenseAction{
		"/api/user/v1/package-purchases/quote":    routepolicy.LicenseRead,
		"/api/user/v1/package-purchases/checkout": routepolicy.LicenseBusiness,
	} {
		route, found := registry.Lookup(http.MethodPost, path)
		require.True(t, found, path)
		require.Equal(t, routepolicy.PortalUser, route.Portal)
		require.Equal(t, mode, route.License)
		require.Equal(t, "cdn:my-user-package:purchase", route.Permission)
		require.Contains(t, grants[constants.CustomerRoleCode], route.Permission)
		require.NotContains(t, grants[constants.OperatorRoleCode], route.Permission)
	}
}

// U-074 and §6.2: keyed writes can detect an in-flight receipt before taking
// the transactional license lock. A quote uses the read path.
func TestM506PackagePurchaseLicensePreflight(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	checker := &m505LicenseCheck{}
	srv := kratosHTTP.NewServer(kratosHTTP.Middleware(idempotencyHeader.Server(), routeDeclarationMiddleware(registry), LicenseMiddleware(registry, checker)))
	for _, policy := range packagePurchaseRoutePolicies() {
		srv.Route("/").POST(policy.Path, func(ctx kratosHTTP.Context) error {
			kratosHTTP.SetOperation(ctx, policy.Operation)
			out, err := ctx.Middleware(func(ctx context.Context, _ any) (any, error) {
				require.Equal(t, policy.License, biz.LicenseAction(ctx))
				return map[string]bool{"ok": true}, nil
			})(ctx, nil)
			if err != nil {
				return err
			}
			return ctx.Result(http.StatusOK, out)
		})
	}
	for _, item := range []struct {
		path                    string
		locked, preflight, code int
		keyed, denyPreflight    bool
	}{
		{"/api/admin/v1/user-packages/assign", 0, 1, http.StatusOK, true, false},
		{"/api/admin/v1/user-packages/42/extend", 0, 1, http.StatusOK, true, false},
		{"/api/user/v1/package-purchases/checkout", 0, 1, http.StatusForbidden, true, true},
		{"/api/user/v1/package-purchases/checkout", 1, 0, http.StatusOK, false, false},
		{"/api/user/v1/package-purchases/quote", 0, 0, http.StatusOK, true, true},
	} {
		*checker = m505LicenseCheck{denyPreflight: item.denyPreflight}
		request := httptest.NewRequest(http.MethodPost, item.path, nil)
		if item.keyed {
			request.Header.Set(idempotencyHeader.Header, "FAKE-M506-receipt")
		}
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, request)
		require.Equal(t, item.code, response.Code, response.Body.String())
		require.Equal(t, item.locked, checker.locked)
		require.Equal(t, item.preflight, checker.preflight)
	}
}
