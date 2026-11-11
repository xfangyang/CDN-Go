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

// R-AUTH-06 and U-070: operators can adjust balances with a distinct grant,
// while approval remains with finance reviewers.
func TestM505FinancePermissions(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	grants, err := biz.BuiltinRolePermissions(registry)
	require.NoError(t, err)

	approve, found := registry.Lookup(http.MethodPost, "/api/admin/v1/orders/{id}/approve")
	require.True(t, found)
	adjust, found := registry.Lookup(http.MethodPost, "/api/admin/v1/balances/{user_id}/adjust")
	require.True(t, found)
	require.NotEqual(t, approve.Permission, adjust.Permission)
	require.NotContains(t, grants[constants.OperatorRoleCode], approve.Permission)
	require.Contains(t, grants[constants.OperatorRoleCode], adjust.Permission)
	for _, route := range []routepolicy.Route{approve, adjust} {
		require.Equal(t, routepolicy.LicenseBusiness, route.License)
		require.Contains(t, grants[constants.FinanceRoleCode], route.Permission)
		require.NotContains(t, grants[constants.ViewerRoleCode], route.Permission)
		require.NotContains(t, grants[constants.CustomerRoleCode], route.Permission)
	}

	recharge, found := registry.Lookup(http.MethodPost, "/api/user/v1/recharges")
	require.True(t, found)
	require.Equal(t, routepolicy.PortalUser, recharge.Portal)
	require.Contains(t, grants[constants.CustomerRoleCode], recharge.Permission)

	zone, found := registry.Lookup(http.MethodGet, "/api/admin/v1/recharge-statistics/time-zone")
	require.True(t, found)
	require.Equal(t, routepolicy.PortalAdmin, zone.Portal)
	require.Equal(t, routepolicy.LicenseRead, zone.License)
	require.Contains(t, grants[constants.FinanceRoleCode], zone.Permission)
	require.NotContains(t, grants[constants.CustomerRoleCode], zone.Permission)
}

type m505LicenseCheck struct {
	locked, preflight int
	denyPreflight     bool
}

func (c *m505LicenseCheck) CheckWrite(context.Context) error {
	c.locked++
	return nil
}

func (c *m505LicenseCheck) CheckWritePreflight(context.Context) error {
	c.preflight++
	if c.denyPreflight {
		return biz.LicenseDenied()
	}
	return nil
}

// R-LIC-05 and §6.2: only keyed writes with a transactional license guard use the snapshot check.
func TestM505FinanceLicensePreflight(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	checker := &m505LicenseCheck{}
	srv := kratosHTTP.NewServer(kratosHTTP.Middleware(idempotencyHeader.Server(), routeDeclarationMiddleware(registry), LicenseMiddleware(registry, checker)))
	for _, path := range []string{"/api/admin/v1/orders/{id}/approve", "/api/admin/v1/payment-wallets"} {
		route, found := registry.Lookup(http.MethodPost, path)
		require.True(t, found)
		srv.Route("/").POST(path, func(ctx kratosHTTP.Context) error {
			kratosHTTP.SetOperation(ctx, route.Operation)
			out, err := ctx.Middleware(func(ctx context.Context, _ any) (any, error) {
				require.Equal(t, routepolicy.LicenseBusiness, biz.LicenseAction(ctx))
				return map[string]bool{"ok": true}, nil
			})(ctx, nil)
			if err != nil {
				return err
			}
			return ctx.Result(http.StatusOK, out)
		})
	}
	for _, test := range []struct {
		path                      string
		keyed, denied             bool
		status, locked, preflight int
	}{
		{"/api/admin/v1/orders/42/approve", true, false, http.StatusOK, 0, 1},
		{"/api/admin/v1/orders/42/approve", true, true, http.StatusForbidden, 0, 1},
		{"/api/admin/v1/orders/42/approve", false, false, http.StatusOK, 1, 0},
		{"/api/admin/v1/payment-wallets", true, false, http.StatusOK, 1, 0},
	} {
		*checker = m505LicenseCheck{denyPreflight: test.denied}
		request := httptest.NewRequest(http.MethodPost, test.path, nil)
		if test.keyed {
			request.Header.Set(idempotencyHeader.Header, "TEST-M505-receipt")
		}
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, request)
		require.Equal(t, test.status, response.Code, response.Body.String())
		require.Equal(t, test.locked, checker.locked)
		require.Equal(t, test.preflight, checker.preflight)
	}
}
