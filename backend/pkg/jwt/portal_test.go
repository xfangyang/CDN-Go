package jwt

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"context"
	"github.com/stretchr/testify/require"
	authn "github.com/tx7do/kratos-authn/engine"
	"testing"
)

func TestM201SecurityClaims_R_AUTH_01(t *testing.T) {
	for _, audience := range []string{AudienceAdmin, AudienceUser, AudienceOpen} {
		payload := &authenticationV1.UserTokenPayload{UserId: 42, Audience: audience, UserType: PortalUserType(audience), TokenPurpose: PurposeAccess, SecurityVersion: 9007199254740993}
		claims := NewUserTokenAuthClaims(payload, nil)
		_, _, version, err := ValidateSecurityClaims(claims, PurposeAccess, audience)
		require.NoError(t, err)
		require.Equal(t, uint64(9007199254740993), version)
		decoded, err := NewUserTokenPayloadWithClaims(claims)
		require.NoError(t, err)
		require.Equal(t, audience, decoded.Audience)
		for _, other := range []string{AudienceAdmin, AudienceUser, AudienceOpen} {
			if other != audience {
				_, _, _, err = ValidateSecurityClaims(claims, PurposeAccess, other)
				require.Error(t, err)
			}
		}
		_, _, _, err = ValidateSecurityClaims(claims, PurposeRefresh, audience)
		require.Error(t, err)
	}
	for _, mutation := range []func(*authn.AuthClaims){
		func(c *authn.AuthClaims) { delete(*c, "aud") },
		func(c *authn.AuthClaims) { (*c)["aud"] = []string{AudienceAdmin, AudienceUser} },
		func(c *authn.AuthClaims) { (*c)["aud"] = []string{"unknown"} },
		func(c *authn.AuthClaims) { delete(*c, "purpose") },
		func(c *authn.AuthClaims) { (*c)["user_type"] = UserTypeCustomer },
		func(c *authn.AuthClaims) { (*c)["security_version"] = "01" },
		func(c *authn.AuthClaims) { (*c)["security_version"] = "-1" },
		func(c *authn.AuthClaims) { (*c)["security_version"] = 1 },
		func(c *authn.AuthClaims) { (*c)["security_version"] = "18446744073709551616" },
	} {
		claims := NewUserTokenAuthClaims(&authenticationV1.UserTokenPayload{UserId: 42}, nil)
		mutation(claims)
		_, _, _, err := ValidateSecurityClaims(claims, PurposeAccess, AudienceAdmin)
		require.Error(t, err)
	}
	_, _, _, err := ValidateSecurityClaims(nil, PurposeAccess, AudienceAdmin)
	require.Error(t, err)
	require.Equal(t, authenticationV1.ClientType_app, PortalClientType(WithAudience(context.Background(), AudienceUser)))
	require.Equal(t, authenticationV1.ClientType_admin, PortalClientType(context.Background()))
}
