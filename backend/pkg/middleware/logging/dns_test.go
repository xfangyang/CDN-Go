package logging

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"github.com/go-kratos/kratos/v2/log"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// M4-02 / §6.5: a credentials envelope is omitted before transport or HTTP audit serialization.
func TestM402DNSCredentialsNeverEnterAuditOrTransport(t *testing.T) {
	for _, op := range []string{"/cdn.admin.service.v1.DNSAccountService/Create", "/cdn.admin.service.v1.DNSAccountService/Update"} {
		t.Run(op, func(t *testing.T) {
			env := newAuditServer(t)
			env.fire("POST", "/case/42", map[string]string{"Content-Type": "application/json", "X-Test-Operation": op}, `{"data":{"credentialsJson":"FAKE_M402_PRIVATE_ENVELOPE"}}`, "")
			require.Len(t, env.capture.api, 1)
			require.Equal(t, hiddenSecurityRequest{}.Redact(), env.capture.api[0].GetRequestBody())
			var output bytes.Buffer
			server := khttp.NewServer(khttp.Middleware(Transport(log.NewStdLogger(&output))))
			server.Route("/").POST("/secret", func(ctx khttp.Context) error {
				khttp.SetOperation(ctx, op)
				request := &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{CredentialsJson: trans.Ptr("FAKE_M402_PRIVATE_ENVELOPE")}}
				_, e := ctx.Middleware(func(context.Context, any) (any, error) { return request.Data, nil })(ctx, request)
				return e
			})
			server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/secret", strings.NewReader(`{}`)))
			require.Contains(t, output.String(), hiddenSecurityRequest{}.Redact())
			require.NotContains(t, output.String(), "FAKE_M402_PRIVATE_ENVELOPE")
		})
	}
}
