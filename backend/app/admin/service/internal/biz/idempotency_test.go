package biz

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"

	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/idempotency"
	idempotencyHeader "cdn-go/pkg/middleware/idempotency"
)

type conflictRepository struct{ err error }

func (r conflictRepository) Claim(context.Context, idempotency.Scope, string, time.Time) (*idempotency.Record, error) {
	return nil, r.err
}
func (conflictRepository) Save(context.Context, idempotency.Scope, string, []byte, time.Time, time.Time) error {
	panic("conflict cannot save")
}

// M0-04：业务适配将公共错误映射成稳定的 HTTP 409 原因和中文提示。 / The business adapter maps common errors to stable HTTP 409 reasons and Chinese messages.
func TestIdempotent_M0_04_HTTPReasons(t *testing.T) {
	for _, test := range []struct {
		err             error
		reason, message string
		status          int
	}{
		{idempotency.ErrConflict, "IDEMPOTENCY_CONFLICT", "幂等键已用于其他请求", 409},
		{idempotency.ErrInProgress, "IDEMPOTENCY_IN_PROGRESS", "相同请求正在处理中", 409},
		{idempotency.ErrInvalid, "BAD_REQUEST", "请求参数无效", 400},
	} {
		t.Run(test.reason, func(t *testing.T) {
			executor, err := idempotency.New("master", "POST /test")
			require.NoError(t, err)
			srv := kratosHTTP.NewServer(kratosHTTP.Middleware(idempotencyHeader.Server()), kratosHTTP.ErrorEncoder(apicontract.ErrorEncoder))
			srv.Route("/").POST("/test", func(ctx kratosHTTP.Context) error {
				next := ctx.Middleware(func(ctx context.Context, _ any) (any, error) {
					result, err := Idempotent(ctx, executor, conflictRepository{test.err}, idempotency.Identity{Kind: "user", ID: 42}, "POST /test", []byte("normalized"), func(context.Context) error { return nil }, func(context.Context) ([]byte, error) { t.Fatal("conflict executed business"); return nil, nil })
					return result, err
				})
				_, err := next(ctx, nil)
				return err
			})
			request := httptest.NewRequest(http.MethodPost, "/test", nil)
			request.Header.Set(idempotencyHeader.Header, "test-only-key")
			response := httptest.NewRecorder()
			srv.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code)
			var body struct {
				Code            int
				Reason, Message string
				Metadata        map[string]string
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			require.Equal(t, test.status, body.Code)
			require.Equal(t, test.reason, body.Reason)
			require.Equal(t, test.message, body.Message)
			require.NotNil(t, body.Metadata)
		})
	}
}
