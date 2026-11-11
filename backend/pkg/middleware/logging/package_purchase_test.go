package logging

import (
	"testing"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"

	"github.com/stretchr/testify/require"
)

// U-074: the transport and API audit log share this policy for private
// checkout input, including the confirmation and any requested coupon.
func TestM506PackagePurchaseAuditPolicy(t *testing.T) {
	require.True(t, securityOperation(user.OperationMyPackagePurchaseServiceQuote))
	require.True(t, securityOperation(user.OperationMyPackagePurchaseServiceCheckout))
	require.False(t, securityOperation(admin.OperationPackagePurchaseServiceAssign))
}
