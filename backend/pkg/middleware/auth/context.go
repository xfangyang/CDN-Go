package auth

import (
	"context"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
)

type ctxKey string

var (
	authClaimsContextKey = ctxKey("authn-claims")
)

func NewContext(parent context.Context, claims *authenticationV1.UserTokenPayload) context.Context {
	RecordAuditIdentity(parent, claims)
	return context.WithValue(parent, authClaimsContextKey, claims)
}

type auditIdentityKey struct{}
type auditIdentity struct {
	claims *authenticationV1.UserTokenPayload
}

// CaptureAuditIdentity lets outer audit middleware observe the verified child context.
func CaptureAuditIdentity(ctx context.Context) context.Context {
	return context.WithValue(ctx, auditIdentityKey{}, &auditIdentity{})
}

// RecordAuditIdentity is audit metadata only: it never authenticates or authorizes a request.
func RecordAuditIdentity(ctx context.Context, claims *authenticationV1.UserTokenPayload) {
	if captured, ok := ctx.Value(auditIdentityKey{}).(*auditIdentity); ok {
		captured.claims = claims
	}
}
func AuditIdentity(ctx context.Context) *authenticationV1.UserTokenPayload {
	if claims, err := FromContext(ctx); err == nil {
		return claims
	}
	if captured, ok := ctx.Value(auditIdentityKey{}).(*auditIdentity); ok {
		return captured.claims
	}
	return nil
}

func FromContext(ctx context.Context) (*authenticationV1.UserTokenPayload, error) {
	claims, ok := ctx.Value(authClaimsContextKey).(*authenticationV1.UserTokenPayload)
	if !ok {
		return nil, ErrMissingJwtToken
	}
	return claims, nil
}
