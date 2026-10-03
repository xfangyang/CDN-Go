package idempotency

import (
	"context"
	"net/http"
	"net/http/httptest"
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
