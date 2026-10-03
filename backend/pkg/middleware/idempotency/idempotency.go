// Package idempotency 只提取请求头，不执行幂等或缓存。 / Package idempotency only extracts request headers without enforcing idempotency or caching.
package idempotency

import (
	"context"

	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport"
)

const Header = "Idempotency-Key"

type keyContext struct{}

// Key 返回原始幂等键，缺失时为空。 / Key returns the original header, or an empty string when absent.
func Key(ctx context.Context) string { value, _ := ctx.Value(keyContext{}).(string); return value }

// Server 只读取头并写入上下文，业务自行决定是否启用幂等。 / Server only copies the header to context; the business opts into idempotency.
func Server() middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, request any) (any, error) {
			value := ""
			if tr, ok := transport.FromServerContext(ctx); ok {
				value = tr.RequestHeader().Get(Header)
			}
			return next(context.WithValue(ctx, keyContext{}, value), request)
		}
	}
}
