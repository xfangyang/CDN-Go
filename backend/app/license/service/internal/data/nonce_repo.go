package data

import (
	"context"
	"github.com/redis/go-redis/v9"
	"time"
)

// NonceRepo 只使用授权中心 Redis 命名空间和原子 SET NX。 / Atomic SET NX in the license-only namespace.
type NonceRepo struct{ client redis.Cmdable }

func NewNonceRepo(c redis.Cmdable) *NonceRepo { return &NonceRepo{client: c} }
func (r *NonceRepo) Claim(ctx context.Context, deployment, nonce string, ttl time.Duration) (bool, error) {
	return r.client.SetNX(ctx, "cdn-license:client:nonce:v1:"+deployment+":"+nonce, "1", ttl).Result()
}
