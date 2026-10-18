package biz

import (
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	appjwt "cdn-go/pkg/jwt"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
	"time"
)

func TestM201Identity_R_AUTH_01_07_08(t *testing.T) {
	for _, kind := range []string{appjwt.UserTypeAdmin, appjwt.UserTypeCustomer, "", "MACHINE"} {
		for _, audience := range []string{appjwt.AudienceAdmin, appjwt.AudienceUser} {
			u := &identityV1.User{Id: trans.Ptr(uint32(42)), UserType: trans.Ptr(kind), Status: identityV1.User_NORMAL.Enum()}
			err := CheckMasterIdentity(u, audience)
			require.Equal(t, kind == appjwt.PortalUserType(audience), err == nil)
			u.TenantId = trans.Ptr(uint32(3))
			require.Error(t, CheckMasterIdentity(u, audience))
			u.TenantId = nil
			u.Status = identityV1.User_DISABLED.Enum()
			require.Error(t, CheckMasterIdentity(u, audience))
		}
	}
	require.Error(t, CheckMasterIdentity(nil, appjwt.AudienceUser))
	require.Error(t, CheckMasterIdentity(&identityV1.User{}, appjwt.AudienceAdmin))
	require.NoError(t, CheckCustomerRoles([]string{CustomerRole}))
	for _, roles := range [][]string{nil, {CustomerRole, "super_admin"}, {"platform:admin"}, {CustomerRole, CustomerRole}} {
		require.Error(t, CheckCustomerRoles(roles))
	}
}

func TestM201TOTP_R_AUTH_02(t *testing.T) {
	const secret = "JBSWY3DPEHPK3PXP" // Test-only RFC-compatible material.
	now := time.Unix(1800000000, 0)
	for _, offset := range []int{-2, -1, 0, 1, 2} {
		code, err := totp.GenerateCode(secret, now.Add(time.Duration(offset)*30*time.Second))
		require.NoError(t, err)
		require.Equal(t, offset >= -1 && offset <= 1, VerifyMasterTOTP(code, secret, now))
	}
	for _, code := range []string{"", "12345", "1234567", "abcdef"} {
		require.False(t, VerifyMasterTOTP(code, secret, now))
	}
	require.False(t, VerifyMasterTOTP("123456", "!invalid!", now))
}
