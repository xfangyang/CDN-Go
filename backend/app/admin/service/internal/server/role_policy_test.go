package server

import (
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/constants"
	"github.com/stretchr/testify/require"
)

// M2-03 / R-AUTH-06: every real registry capability must have an explicit role classification.
func TestM203ActualRegistryRolePolicyIsComplete(t *testing.T) {
	registry, err := NewRouteRegistry("/events")
	require.NoError(t, err)
	matrix, err := biz.BuiltinRolePermissions(registry)
	require.NoError(t, err)
	classes := constants.MasterPermissionClasses()
	for _, route := range registry.Routes() {
		if route.Public {
			continue
		}
		require.Contains(t, classes, route.Permission, route.Path)
		require.Contains(t, matrix[constants.SuperAdminRoleCode], route.Permission)
		if classes[route.Permission] == constants.PermissionSystem {
			for _, role := range []string{constants.OperatorRoleCode, constants.FinanceRoleCode, constants.ViewerRoleCode, constants.CustomerRoleCode} {
				require.NotContains(t, matrix[role], route.Permission)
			}
		}
	}
}
