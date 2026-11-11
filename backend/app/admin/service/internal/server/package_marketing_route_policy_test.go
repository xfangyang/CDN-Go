package server

import (
	"net/http"
	"testing"

	"cdn-go/pkg/routepolicy"

	"github.com/stretchr/testify/require"
)

// R-AUTH-06 and R-LIC-05: marketing reads and writes require distinct grants.
func TestM504MarketingRouteBoundaries(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	for _, resource := range []string{"/api/admin/v1/marketing-rules", "/api/admin/v1/coupons"} {
		for _, endpoint := range []struct {
			method, suffix, permission string
			license                    routepolicy.LicenseAction
		}{
			{http.MethodGet, "", "cdn:package:view", routepolicy.LicenseRead},
			{http.MethodGet, "/{id}", "cdn:package:view", routepolicy.LicenseRead},
			{http.MethodPost, "", "cdn:package:manage", routepolicy.LicenseBusiness},
			{http.MethodPut, "/{id}", "cdn:package:manage", routepolicy.LicenseBusiness},
			{http.MethodPost, "/{id}/enable", "cdn:package:manage", routepolicy.LicenseBusiness},
			{http.MethodPost, "/{id}/disable", "cdn:package:manage", routepolicy.LicenseBusiness},
		} {
			route, found := registry.Lookup(endpoint.method, resource+endpoint.suffix)
			require.True(t, found, "%s %s%s", endpoint.method, resource, endpoint.suffix)
			require.False(t, route.Public)
			require.Equal(t, routepolicy.PortalAdmin, route.Portal)
			require.Equal(t, endpoint.permission, route.Permission)
			require.Equal(t, endpoint.license, route.License)
		}
		_, found := registry.Lookup(http.MethodDelete, resource+"/{id}")
		require.False(t, found)
	}
	usage, found := registry.Lookup(http.MethodGet, "/api/admin/v1/coupon-usages")
	require.True(t, found)
	require.False(t, usage.Public)
	require.Equal(t, routepolicy.PortalAdmin, usage.Portal)
	require.Equal(t, "cdn:package:view", usage.Permission)
	require.Equal(t, routepolicy.LicenseRead, usage.License)
}
