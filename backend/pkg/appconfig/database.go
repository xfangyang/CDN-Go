// Package appconfig 提供服务独立的本地配置与数据库连接。 / Package appconfig loads service-scoped local configuration and database connections.
package appconfig

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/config/file"
	_ "github.com/go-kratos/kratos/v2/encoding/yaml"
	"github.com/jackc/pgx/v5"
	_ "github.com/lib/pq"
	entCrud "github.com/tx7do/go-crud/entgo"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
)

// Load 只读取本地文件，不初始化 Redis、日志器、注册中心或服务。 / Load local files without constructing Redis, logging, discovery or servers.
func Load(path, prefix string) (result *conf.Bootstrap, err error) {
	provider := config.New(config.WithSource(file.NewSource(path)))
	defer func() { err = errors.Join(err, provider.Close()) }()
	if err = provider.Load(); err != nil {
		return nil, fmt.Errorf("load local configuration: %w", err)
	}
	result = new(conf.Bootstrap)
	if err = provider.Scan(result); err != nil {
		return nil, fmt.Errorf("decode local configuration: %w", err)
	}
	ApplyEnvironment(result, prefix)
	return result, nil
}

// ApplyEnvironment 使用服务专属变量覆盖连接信息，不拼接或输出凭据。 / Override connection settings from service-specific variables without composing or logging credentials.
func ApplyEnvironment(cfg *conf.Bootstrap, prefix string) {
	if cfg == nil {
		return
	}
	if cfg.Data == nil {
		cfg.Data = new(conf.Data)
	}
	if cfg.Data.Database == nil {
		cfg.Data.Database = new(conf.Data_Database)
	}
	if value, ok := os.LookupEnv(prefix + "_DATABASE_DSN"); ok {
		cfg.Data.Database.Source = value
	}
	if cfg.Data.Redis == nil {
		cfg.Data.Redis = new(conf.Data_Redis)
	}
	if value, ok := os.LookupEnv(prefix + "_REDIS_ADDR"); ok {
		cfg.Data.Redis.Addr = value
	}
	if value, ok := os.LookupEnv(prefix + "_REDIS_PASSWORD"); ok {
		cfg.Data.Redis.Password = value
	}
}

// OpenDatabase 为运行时和迁移命令创建同一种 PostgreSQL 连接，不运行任何 DDL。 / Open PostgreSQL consistently for runtime and migration commands without executing DDL.
func OpenDatabase(ctx context.Context, cfg *conf.Data_Database) (*entsql.Driver, error) {
	if cfg == nil || strings.TrimSpace(cfg.Source) == "" {
		return nil, fmt.Errorf("PostgreSQL data.database.source or service DATABASE_DSN environment variable is required")
	}
	if cfg.GetDriver() != "postgres" {
		return nil, fmt.Errorf("runtime database driver must be postgres")
	}
	if cfg.GetMigrate() {
		return nil, fmt.Errorf("data.database.migrate is no longer supported; run the migrate subcommand explicitly")
	}
	// 驱动错误可能包含 DSN；错误链保留原因，但日志展示不含凭据。 / Driver errors may contain DSNs; preserve the cause chain without printing credentials.
	if _, err := pgx.ParseConfig(cfg.Source); err != nil {
		return nil, &connectionError{"invalid PostgreSQL connection configuration", err}
	}
	driver, err := entCrud.CreateDriver("postgres", cfg.Source, cfg.GetEnableTrace(), cfg.GetEnableMetrics())
	if err != nil {
		return nil, &connectionError{"open PostgreSQL connection failed", err}
	}
	db := driver.DB()
	if cfg.MaxIdleConnections != nil {
		db.SetMaxIdleConns(int(cfg.GetMaxIdleConnections()))
	}
	if cfg.MaxOpenConnections != nil {
		db.SetMaxOpenConns(int(cfg.GetMaxOpenConnections()))
	}
	if cfg.ConnectionMaxLifetime != nil {
		db.SetConnMaxLifetime(cfg.ConnectionMaxLifetime.AsDuration())
	}
	if err = db.PingContext(ctx); err != nil {
		return nil, &connectionError{"connect PostgreSQL failed", errors.Join(err, driver.Close())}
	}
	return driver, nil
}

type connectionError struct {
	message string
	cause   error
}

func (e *connectionError) Error() string { return e.message }
func (e *connectionError) Unwrap() error { return e.cause }
