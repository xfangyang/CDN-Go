package jwt

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"context"
	"fmt"
	authn "github.com/tx7do/kratos-authn/engine"
	"strconv"
)

const (
	AudienceAdmin    = "cdn-admin"
	AudienceUser     = "cdn-user"
	AudienceOpen     = "cdn-open"
	PurposeAccess    = "access"
	PurposeRefresh   = "refresh"
	UserTypeAdmin    = "ADMIN"
	UserTypeCustomer = "CUSTOMER"
	UserTypeMachine  = "MACHINE"
)

type audienceKey struct{}

// WithAudience is set only from the reviewed route, never request clientType. / 由路由设置门户。
func WithAudience(ctx context.Context, audience string) context.Context {
	return context.WithValue(ctx, audienceKey{}, audience)
}
func RequiredAudience(ctx context.Context) string {
	value, _ := ctx.Value(audienceKey{}).(string)
	return value
}
func PortalAudience(ctx context.Context) string {
	if value := RequiredAudience(ctx); value != "" {
		return value
	}
	return AudienceAdmin
}
func PortalClientType(ctx context.Context) authenticationV1.ClientType {
	if PortalAudience(ctx) == AudienceUser {
		return authenticationV1.ClientType_app
	}
	return authenticationV1.ClientType_admin
}
func PortalUserType(audience string) string {
	switch audience {
	case AudienceAdmin:
		return UserTypeAdmin
	case AudienceUser:
		return UserTypeCustomer
	case AudienceOpen:
		return UserTypeMachine
	}
	return ""
}

// ValidateSecurityClaims rejects legacy tokens and token-kind confusion. / 拒绝缺失受众或用途混淆。
func ValidateSecurityClaims(claims *authn.AuthClaims, purpose, audience string) (string, string, uint64, error) {
	if claims == nil {
		return "", "", 0, fmt.Errorf("missing security claims")
	}
	aud, err := claims.GetAudience()
	if err != nil || len(aud) != 1 || PortalUserType(aud[0]) == "" || (audience != "" && aud[0] != audience) {
		return "", "", 0, fmt.Errorf("invalid token audience")
	}
	kind, err := claims.GetString("purpose")
	if err != nil || kind != purpose {
		return "", "", 0, fmt.Errorf("invalid token purpose")
	}
	userType, err := claims.GetString("user_type")
	if err != nil || userType != PortalUserType(aud[0]) {
		return "", "", 0, fmt.Errorf("invalid token identity")
	}
	version, err := claims.GetString("security_version")
	if err != nil {
		return "", "", 0, fmt.Errorf("invalid security version")
	}
	revision, err := strconv.ParseUint(version, 10, 64)
	if err != nil || strconv.FormatUint(revision, 10) != version {
		return "", "", 0, fmt.Errorf("invalid security version")
	}
	return aud[0], userType, revision, nil
}
