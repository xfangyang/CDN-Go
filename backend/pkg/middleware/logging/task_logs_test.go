package logging

import (
	auditV1 "cdn-go/api/gen/go/audit/service/v1"
	pkgjwt "cdn-go/pkg/jwt"
	"context"
	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
)

func TestM205AuditIdentityRejectsForgedJWT(t *testing.T) {
	env := newAuditServer(t)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{pkgjwt.ClaimFieldUserID: float64(999), "sub": "test-only-forged"}).SignedString([]byte("test-only-wrong-key"))
	require.NoError(t, err)
	env.fire(http.MethodPut, "/case/42", map[string]string{"Authorization": "Bearer " + token, "X-Test-Operation": "/cdn.user.service.v1.CustomerMessageService/MarkRead"}, "{}", "")
	require.Len(t, env.capture.operation, 1)
	require.Zero(t, env.capture.operation[0].GetUserId())
	require.Empty(t, env.capture.operation[0].GetUsername())
}
func TestM205LoginStagesAndOwnerResolvedBeforeHash(t *testing.T) {
	for _, tt := range []struct {
		operation, stage string
		partial          bool
	}{
		{"/cdn.user.service.v1.UserAuthService/Login", "", false},
		{"/cdn.user.service.v1.UserAuthService/Login", "MFA_REQUIRED", true},
		{"/cdn.user.service.v1.UserAuthService/Login", "INITIAL_PASSWORD_REQUIRED", true},
		{"/cdn.user.service.v1.UserAuthService/VerifyMfa", "", false},
		{"/cdn.user.service.v1.UserAuthService/CompleteInitialPassword", "", false},
	} {
		env := newAuditServer(t, WithResolveLoginIdentity(func(_ context.Context, row *auditV1.LoginAuditLog) error {
			id := uint32(42)
			row.UserId = &id
			return nil
		}))
		env.fire(http.MethodPost, "/case/42", map[string]string{"Content-Type": "application/json", "X-Test-Operation": tt.operation, "X-Test-Reply-Login-Stage": tt.stage}, `{"username":"test-only-login-owner","password":"test-only-omitted"}`, "")
		require.Len(t, env.capture.login, 1)
		row := env.capture.login[0]
		require.Equal(t, uint32(42), row.GetUserId())
		savedHash := row.GetLogHash()
		require.Equal(t, savedHash, (&LoginAuditLogMiddleware{}).hashLog(row))
		require.NotContains(t, row.String(), "test-only-omitted")
		if tt.partial {
			require.Equal(t, auditV1.LoginAuditLog_PARTIAL, row.GetStatus())
		}
	}
}
