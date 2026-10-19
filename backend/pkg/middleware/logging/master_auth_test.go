package logging

import (
	"bytes"
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"context"
	"github.com/go-kratos/kratos/v2/log"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestM201SecurityBodiesOmittedFromAuditAndTransport(t *testing.T) {
	for _, operation := range []string{"/cdn.user.service.v1.UserAccountService/ChangePassword", "/cdn.user.service.v1.UserAccountService/DisableMfa", "/admin.service.v1.MfaService/StartEnrollMethod", "/cdn.admin.service.v1.AccountSecurityService/CompleteInitialPassword"} {
		env := newAuditServer(t)
		env.fire("POST", "/case/42", map[string]string{"Content-Type": "application/json", "X-Test-Operation": operation}, `{"password":"test-only-secret","ticket":"test-only-ticket","totpCode":"123456"}`, "")
		if strings.HasSuffix(operation, "/CompleteInitialPassword") {
			require.Len(t, env.capture.login, 1)
			require.NotContains(t, env.capture.login[0].String(), "test-only-secret")
			require.NotContains(t, env.capture.login[0].String(), "test-only-ticket")
		} else {
			require.Len(t, env.capture.api, 1)
			require.Equal(t, hiddenSecurityRequest{}.Redact(), env.capture.api[0].GetRequestBody())
		}
	}
	var output bytes.Buffer
	server := khttp.NewServer(khttp.Middleware(Transport(log.NewStdLogger(&output))))
	server.Route("/").POST("/secret", func(ctx khttp.Context) error {
		khttp.SetOperation(ctx, "/cdn.user.service.v1.UserAccountService/ChangePassword")
		request := &authenticationV1.ChangeCredentialRequest{OldCredential: "test-only-encrypted"}
		_, err := ctx.Middleware(func(_ context.Context, _ any) (any, error) {
			request.OldCredential = "test-only-plaintext"
			return nil, nil
		})(ctx, request)
		return err
	})
	server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/secret", strings.NewReader(`{}`)))
	require.Contains(t, output.String(), hiddenSecurityRequest{}.Redact())
	require.NotContains(t, output.String(), "test-only-encrypted")
	require.NotContains(t, output.String(), "test-only-plaintext")
}
