package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

// R-AUTH-08: self identity is taken only from the verified customer principal.
func TestM202CustomerOperatorAndSettingsGuard_R_AUTH_08(t *testing.T) {
	require.Error(t, requireMasterSuperAdmin(context.Background()))
	for _, payload := range []*authenticationV1.UserTokenPayload{{UserId: 1, UserType: appjwt.UserTypeAdmin, Audience: appjwt.AudienceAdmin}, {UserId: 1, UserType: appjwt.UserTypeCustomer, Audience: appjwt.AudienceAdmin}, {UserType: appjwt.UserTypeCustomer, Audience: appjwt.AudienceUser}} {
		_, err := customerOperator(auth.NewContext(context.Background(), payload))
		require.Error(t, err)
	}
	ctx := auth.NewContext(context.Background(), &authenticationV1.UserTokenPayload{UserId: 42, UserType: appjwt.UserTypeCustomer, Audience: appjwt.AudienceUser})
	uid, err := customerOperator(ctx)
	require.NoError(t, err)
	require.Equal(t, uint32(42), uid)
	require.Error(t, requireMasterSuperAdmin(ctx))
	ctx = auth.NewContext(context.Background(), &authenticationV1.UserTokenPayload{UserId: 1, UserType: appjwt.UserTypeAdmin, Audience: appjwt.AudienceAdmin, Roles: []string{"super_admin"}})
	require.NoError(t, requireMasterSuperAdmin(ctx))
}
