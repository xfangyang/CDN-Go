package data

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/require"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
)

// M0-06：主控 Redis 消费已覆盖的配置副本，包括显式清空密码。 / Master Redis consumes the overridden clone, including an explicitly cleared password.
func TestM006RedisEnvironmentOverridesClonedConfig(t *testing.T) {
	for _, password := range []string{"fake-m006-redis-environment-password", ""} {
		name := "password"
		if password == "" {
			name = "empty-password"
		}
		t.Run(name, func(t *testing.T) {
			server := miniredis.RunT(t)
			server.RequireAuth(password)
			t.Setenv("CDN_MASTER_REDIS_ADDR", server.Addr())
			t.Setenv("CDN_MASTER_REDIS_PASSWORD", password)
			cfg := &conf.Bootstrap{Data: &conf.Data{Redis: &conf.Data_Redis{Addr: "127.0.0.1:1", Password: "fake-stale-redis-password", Db: 3}}}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			bootstrapCtx := bootstrap.NewContextWithParam(ctx, nil, cfg, bLogger.NopLogger())
			client, cleanup, err := NewRedisClient(bootstrapCtx)
			require.NoError(t, err)
			require.NotNil(t, client)
			t.Cleanup(cleanup)
			require.NoError(t, client.Ping(ctx).Err())
			require.Equal(t, server.Addr(), client.Options().Addr)
			require.Equal(t, password, client.Options().Password)
			require.Equal(t, 3, client.Options().DB)
			require.Equal(t, "127.0.0.1:1", bootstrapCtx.GetConfig().GetData().GetRedis().GetAddr())
			require.Equal(t, "fake-stale-redis-password", bootstrapCtx.GetConfig().GetData().GetRedis().GetPassword())
		})
	}
}
