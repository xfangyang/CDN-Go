package server

import (
	"net/http"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"

	"github.com/stretchr/testify/require"
)

func TestM508ReceivableRouteBoundaries(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	grants, err := biz.BuiltinRolePermissions(registry)
	require.NoError(t, err)
	for _, test := range []struct {
		method, path, permission string
		write                    bool
	}{
		{http.MethodGet, "/api/admin/v1/receivables", "cdn:finance:view", false},
		{http.MethodPost, "/api/admin/v1/receivables", "cdn:finance:manage", true},
		{http.MethodPost, "/api/admin/v1/receivables/{id}/settle", "cdn:finance:manage", true},
	} {
		route, found := registry.Lookup(test.method, test.path)
		require.True(t, found)
		require.Equal(t, routepolicy.PortalAdmin, route.Portal)
		require.Equal(t, test.permission, route.Permission)
		require.Contains(t, grants[constants.FinanceRoleCode], route.Permission)
		require.NotContains(t, grants[constants.CustomerRoleCode], route.Permission)
		require.Equal(t, test.write, financeWriteChecksLicenseInTransaction(route.Operation))
		if test.write {
			require.Equal(t, routepolicy.LicenseBusiness, route.License)
			require.NotContains(t, grants[constants.ViewerRoleCode], route.Permission)
		} else {
			require.Equal(t, routepolicy.LicenseRead, route.License)
		}
	}
	_, found := registry.Lookup(http.MethodGet, "/api/user/v1/receivables")
	require.False(t, found)
}
