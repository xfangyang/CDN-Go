package idempotency

import (
	"cdn-go/pkg/apicontract"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
)

// M0-04：真实 HTTP 中间件只提取原始请求头，不读取 body 或跳过业务。 / Real HTTP middleware only extracts the original header, without reading the body or skipping business logic.
func TestServer_M0_04_ReadOnlyHeader(t *testing.T) {
	for _, key := range []string{"", "test-only-Key_With_Case"} {
		srv := kratosHTTP.NewServer(kratosHTTP.Middleware(Server()))
		calls := 0
		srv.Route("/").POST("/test", func(ctx kratosHTTP.Context) error {
			handler := ctx.Middleware(func(ctx context.Context, request any) (any, error) {
				calls++
				require.Equal(t, key, Key(ctx))
				require.Equal(t, "business payload", request)
				return "ok", nil
			})
			_, err := handler(ctx, "business payload")
			return err
		})
		req := httptest.NewRequest(http.MethodPost, "/test?Idempotency-Key=query-is-ignored", nil)
		if key != "" {
			req.Header.Set(Header, key)
		}
		srv.ServeHTTP(httptest.NewRecorder(), req)
		srv.ServeHTTP(httptest.NewRecorder(), req)
		require.Equal(t, 2, calls)
	}
}

// M0-R1：只允许单个 1–128 可见 ASCII 键，缺失头仍可不用幂等。 / Validate header syntax without consuming business payloads.
func TestM0R1InvalidIdempotencyHeaders(t *testing.T) {
	for _, tc := range []struct {
		values []string
		status int
	}{
		{nil, 200}, {[]string{"!"}, 200}, {[]string{strings.Repeat("~", 128)}, 200},
		{[]string{""}, 400}, {[]string{strings.Repeat("x", 129)}, 400}, {[]string{"has space"}, 400},
		{[]string{"中文"}, 400}, {[]string{"a\tb"}, 400}, {[]string{"a\x7fb"}, 400}, {[]string{"first", "second"}, 400},
	} {
		srv := kratosHTTP.NewServer(kratosHTTP.Middleware(Server()), kratosHTTP.ErrorEncoder(apicontract.ErrorEncoder))
		called := false
		srv.Route("/").POST("/test", func(ctx kratosHTTP.Context) error {
			_, err := ctx.Middleware(func(context.Context, any) (any, error) { called = true; return nil, nil })(ctx, nil)
			return err
		})
		request := httptest.NewRequest("POST", "/test", nil)
		if tc.values != nil {
			request.Header[Header] = tc.values
		}
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, request)
		require.Equal(t, tc.status, response.Code, "values=%q body=%s", tc.values, response.Body.String())
		require.Equal(t, tc.status == 200, called)
	}
}
