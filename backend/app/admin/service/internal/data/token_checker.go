package data

import (
	"context"

	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"

	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
)

type TokenChecker struct {
	log *bLogger.Helper

	authenticator *Authenticator
	identity      interface {
		ValidateIdentity(context.Context, *authenticationV1.UserTokenPayload) error
	}
}

func NewTokenChecker(
	ctx *bootstrap.Context,
	authenticator *Authenticator,
	_ authenticationV1.ClientType,
	identity interface {
		ValidateIdentity(context.Context, *authenticationV1.UserTokenPayload) error
	},
) auth.AccessTokenChecker {
	checker := &TokenChecker{
		log:           bLogger.NewHelper(ctx.GetLogger().With("module", "token-checker/auth/middleware")),
		authenticator: authenticator,
		identity:      identity,
	}
	return checker
}

// IsValidAccessToken checks if the access token is valid for the given user ID.
func (tc *TokenChecker) IsValidAccessToken(ctx context.Context, accessToken string, skipRedis bool) (bool, *authenticationV1.UserTokenPayload) {
	if tc.identity == nil {
		return false, nil
	}
	resp, err := tc.authenticator.Authenticate(ctx, &authenticationV1.ValidateTokenRequest{
		Token:         accessToken,
		TokenCategory: authenticationV1.TokenCategory_ACCESS,
		ClientType:    appjwt.PortalClientType(ctx),
		SkipRedis:     trans.Ptr(skipRedis),
	})
	if err != nil {
		return false, nil
	}

	if !resp.IsValid {
		return false, nil
	}
	if tc.identity != nil {
		if err := tc.identity.ValidateIdentity(ctx, resp.Payload); err != nil {
			tc.log.Errorf(ctx, "account security validation failed: %v", err)
			return false, nil
		}
	}

	return true, resp.Payload
}

// IsBlockedAccessToken checks if the access token is blocked for the given user ID.
func (tc *TokenChecker) IsBlockedAccessToken(ctx context.Context, accessToken string) bool {
	resp, err := tc.authenticator.Authenticate(ctx, &authenticationV1.ValidateTokenRequest{
		Token:         accessToken,
		TokenCategory: authenticationV1.TokenCategory_ACCESS,
		ClientType:    appjwt.PortalClientType(ctx),
		SkipRedis:     trans.Ptr(true),
	})
	if err != nil {
		return true
	}
	return !resp.IsValid
}
