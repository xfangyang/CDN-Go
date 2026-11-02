package server

import (
	"cdn-go/pkg/routepolicy"
	"github.com/stretchr/testify/require"
	"testing"
)

// M4-04/R-AUTH-06/R-LIC-05: actual registered actions have explicit DNS scope/intent.
func TestM404ReconcileRouteBoundaries(t *testing.T) {
	r, e := NewRouteRegistry("/events")
	require.NoError(t, e)
	for _, tc := range []struct {
		method, path, permission string
		action                   routepolicy.LicenseAction
	}{{"GET", "/api/admin/v1/dns-reconcile", "cdn:dns:view", routepolicy.LicenseRead}, {"GET", "/api/admin/v1/dns-errors", "cdn:dns:view", routepolicy.LicenseRead}, {"POST", "/api/admin/v1/dns-reconcile/actions", "cdn:dns:manage", routepolicy.LicenseBusiness}, {"POST", "/api/admin/v1/dns-errors/{id}/retry", "cdn:dns:manage", routepolicy.LicenseBusiness}} {
		t.Run(tc.path, func(t *testing.T) {
			route, ok := r.Lookup(tc.method, tc.path)
			require.True(t, ok)
			require.Equal(t, tc.permission, route.Permission)
			require.Equal(t, tc.action, route.License)
			require.Equal(t, routepolicy.PortalAdmin, route.Portal)
			require.False(t, route.Public)
		})
	}
}
