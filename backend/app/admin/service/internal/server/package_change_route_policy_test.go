package server

import (
	"net/http"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"

	"github.com/stretchr/testify/require"
)

// R-AUTH-06 / R-FIN-08: each portal has its own authority and history is
// read-only. Financial settlement checks the write license in its transaction.
func TestM511PackageChangePortalPolicies(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	grants, err := biz.BuiltinRolePermissions(registry)
	require.NoError(t, err)
	for _, test := range []struct {
		path, method, permission, role string
		portal                         routepolicy.Portal
		license                        routepolicy.LicenseAction
	}{
		{"/api/admin/v1/user-packages/{id}/terms", http.MethodGet, "cdn:user-package:view", constants.ViewerRoleCode, routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/changes", http.MethodGet, "cdn:user-package:view", constants.ViewerRoleCode, routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/change-targets", http.MethodGet, "cdn:user-package:manage", constants.OperatorRoleCode, routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/change-quote", http.MethodPost, "cdn:user-package:manage", constants.OperatorRoleCode, routepolicy.PortalAdmin, routepolicy.LicenseRead},
		{"/api/admin/v1/user-packages/{id}/change", http.MethodPost, "cdn:user-package:manage", constants.OperatorRoleCode, routepolicy.PortalAdmin, routepolicy.LicenseBusiness},
		{"/api/user/v1/user-packages/{id}/terms", http.MethodGet, "cdn:my-user-package:view", constants.CustomerRoleCode, routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/changes", http.MethodGet, "cdn:my-user-package:view", constants.CustomerRoleCode, routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/change-targets", http.MethodGet, "cdn:my-user-package:purchase", constants.CustomerRoleCode, routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/change-quote", http.MethodPost, "cdn:my-user-package:purchase", constants.CustomerRoleCode, routepolicy.PortalUser, routepolicy.LicenseRead},
		{"/api/user/v1/user-packages/{id}/change", http.MethodPost, "cdn:my-user-package:purchase", constants.CustomerRoleCode, routepolicy.PortalUser, routepolicy.LicenseBusiness},
	} {
		t.Run(test.path, func(t *testing.T) {
			route, found := registry.Lookup(test.method, test.path)
			require.True(t, found)
			require.Equal(t, test.permission, route.Permission)
			require.Equal(t, test.portal, route.Portal)
			require.Equal(t, test.license, route.License)
			require.Contains(t, grants[test.role], route.Permission)
			require.Equal(t, test.license == routepolicy.LicenseBusiness, packageChangeWriteChecksLicenseInTransaction(route.Operation))
			if test.portal == routepolicy.PortalAdmin {
				require.NotContains(t, grants[constants.CustomerRoleCode], route.Permission)
			}
			if test.role == constants.OperatorRoleCode {
				require.NotContains(t, grants[constants.ViewerRoleCode], route.Permission)
			}
		})
	}
}
