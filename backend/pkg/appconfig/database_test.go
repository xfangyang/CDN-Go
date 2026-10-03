package appconfig

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
)

// M0-05：仅加载本地配置并按服务隔离环境变量，不连接任何依赖。 / Loading is local and service-scoped, without dependency connections.
func TestM005LocalConfigurationEnvironment(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "data.yaml"), []byte("data:\n  database:\n    driver: postgres\n    source: test-only-file-dsn\n  redis:\n    addr: 127.0.0.1:0\n"), 0600))
	t.Setenv("CDN_MASTER_DATABASE_DSN", "test-only-master-dsn")
	t.Setenv("CDN_MASTER_REDIS_ADDR", "127.0.0.1:12345")
	t.Setenv("CDN_MASTER_REDIS_PASSWORD", "test-only-redis-password")
	t.Setenv("CDN_LICENSE_DATABASE_DSN", "test-only-license-dsn")
	master, err := Load(dir, "CDN_MASTER")
	require.NoError(t, err)
	require.Equal(t, "test-only-master-dsn", master.GetData().GetDatabase().GetSource())
	require.Equal(t, "127.0.0.1:12345", master.GetData().GetRedis().GetAddr())
	require.Equal(t, "test-only-redis-password", master.GetData().GetRedis().GetPassword())
	license, err := Load(dir, "CDN_LICENSE")
	require.NoError(t, err)
	require.Equal(t, "test-only-license-dsn", license.GetData().GetDatabase().GetSource())
	require.Equal(t, "127.0.0.1:0", license.GetData().GetRedis().GetAddr())
	ApplyEnvironment(nil, "CDN_MASTER")
}

// M0-05：旧自动迁移开关、错误驱动和缺失连接串均在连接前失败。 / Reject automatic migration, wrong drivers and missing DSNs before connecting.
func TestM005DatabaseConfigurationValidation(t *testing.T) {
	for _, cfg := range []*conf.Data_Database{
		nil,
		{Driver: "postgres"},
		{Driver: "sqlite", Source: "test-only-source"},
		{Driver: "postgres", Source: "test-only-source", Migrate: true},
	} {
		driver, err := OpenDatabase(context.Background(), cfg)
		require.Error(t, err)
		require.Nil(t, driver)
	}
	_, err := OpenDatabase(context.Background(), &conf.Data_Database{Driver: "postgres", Source: "postgres://test-only-user:test-only-secret@localhost:invalid/database"})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "test-only-secret")
	var parsed *pgconn.ParseConfigError
	require.True(t, errors.As(err, &parsed), "preserve the original failure without exposing it in logs")
}
