package logging

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"

	"github.com/go-kratos/kratos/v2/log"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
)

// R-PKG-13 and U-084: both request logs omit the confirmation without
// changing the request the business handler needs to verify.
func TestM511PackageConfirmationsOmittedFromAuditAndTransport(t *testing.T) {
	const marker = "FAKE_M511_CONFIRMATION"
	for _, tc := range []struct {
		operation string
		request   any
	}{
		{admin.OperationUserPackageServiceDelete, &pb.DeleteUserPackageRequest{Confirmation: marker}},
		{admin.OperationPackageChangeServiceApply, &pb.ApplyPackageChangeRequest{Confirmation: marker}},
		{user.OperationMyPackageChangeServiceApply, &pb.ApplyPackageChangeRequest{Confirmation: marker}},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			env := newAuditServer(t)
			env.fire(http.MethodPost, "/case/42", map[string]string{
				"Content-Type": "application/json", "X-Test-Operation": tc.operation,
			}, `{"confirmation":"FAKE_M511_CONFIRMATION"}`, "")
			require.Len(t, env.capture.api, 1)
			require.Equal(t, hiddenSecurityRequest{}.Redact(), env.capture.api[0].GetRequestBody())

			var output bytes.Buffer
			server := khttp.NewServer(khttp.Middleware(Transport(log.NewStdLogger(&output))))
			server.Route("/").POST("/confirm", func(ctx khttp.Context) error {
				khttp.SetOperation(ctx, tc.operation)
				_, err := ctx.Middleware(func(_ context.Context, req any) (any, error) {
					confirmation, ok := req.(interface{ GetConfirmation() string })
					require.True(t, ok)
					require.Equal(t, marker, confirmation.GetConfirmation())
					return nil, nil
				})(ctx, tc.request)
				return err
			})
			server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/confirm", strings.NewReader(`{}`)))
			require.Contains(t, output.String(), hiddenSecurityRequest{}.Redact())
			require.NotContains(t, output.String(), marker)
		})
	}
}
