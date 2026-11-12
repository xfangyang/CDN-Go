package server

import (
	"testing"

	"cdn-go/pkg/routepolicy"

	"github.com/stretchr/testify/require"
)

// M5-02 / M5-09 / R-AUTH-06 / R-LIC-05: sold package reads and writes require distinct grants.
func TestM502UserPackageRouteBoundaries(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	for _, endpoint := range []struct {
		path, method, permission string
		portal                   routepolicy.Portal
		license                  routepolicy.LicenseAction
	}{
		{"/api/admin/v1/user-packages", "GET", "cdn:user-package:view", routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}", "GET", "cdn:user-package:view", routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/enable", "POST", "cdn:user-package:manage", routepolicy.PortalAdmin, routepolicy.LicenseBusiness},
		{"/api/admin/v1/user-packages/{id}/disable", "POST", "cdn:user-package:manage", routepolicy.PortalAdmin, routepolicy.LicenseBusiness},
		{"/api/admin/v1/user-packages/{id}/sync", "POST", "cdn:user-package:manage", routepolicy.PortalAdmin, routepolicy.LicenseBusiness},
		{"/api/admin/v1/user-packages/{id}/adjust-usage", "POST", "cdn:user-package:manage", routepolicy.PortalAdmin, routepolicy.LicenseBusiness},
		{"/api/admin/v1/user-packages/{id}/delete-preview", "POST", "cdn:user-package:manage", routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/delete", "POST", "cdn:user-package:manage", routepolicy.PortalAdmin, routepolicy.LicenseBusiness},
		{"/api/user/v1/user-packages", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/rename", "POST", "cdn:my-user-package:manage", routepolicy.PortalUser, routepolicy.LicenseBusiness},
		{"/api/user/v1/user-packages/{id}/purchase-options", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/traffic-pack-offers", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/upgrade-pack-offers", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/owned-traffic-packs", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/owned-upgrade-packs", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/monitor", "GET", "cdn:user-package:view", routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/usage", "GET", "cdn:user-package:view", routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/package-usage/time-zone", "GET", "cdn:user-package:view", routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/monitor", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/usage", "GET", "cdn:my-user-package:view", routepolicy.PortalUser, routepolicy.LicenseRead},
	} {
		t.Run(endpoint.path, func(t *testing.T) {
			got, ok := registry.Lookup(endpoint.method, endpoint.path)
			require.True(t, ok)
			require.False(t, got.Public)
			require.Equal(t, endpoint.permission, got.Permission)
			require.Equal(t, endpoint.portal, got.Portal)
			require.Equal(t, endpoint.license, got.License)
		})
	}
}
