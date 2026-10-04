package data

import (
	"context"
	"errors"
	"fmt"

	entCrud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"cdn-go/app/admin/service/internal/data/ent"
	_ "cdn-go/app/admin/service/internal/data/ent/runtime"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/appconfig"
)

// NewEntClient 只读核验版本化迁移后创建客户端，不自动建表。 / Check versioned migrations before constructing the client; never create schema at startup.
func NewEntClient(ctx *bootstrap.Context) (*entCrud.EntClient[*ent.Client], func(), error) {
	if ctx == nil {
		return nil, nil, fmt.Errorf("database bootstrap configuration is required")
	}
	cfg := ctx.GetConfig()
	if cfg == nil {
		return nil, nil, fmt.Errorf("database bootstrap configuration is required")
	}
	// GetConfig 返回副本，环境覆盖后必须继续使用同一份配置。 / GetConfig returns a clone; consume the same config after environment overrides.
	appconfig.ApplyEnvironment(cfg, "CDN_MASTER")
	runner, err := appconfig.MigrationRunner("CDN_MASTER", migrations.Files)
	if err != nil {
		return nil, nil, fmt.Errorf("validate embedded master migrations: %w", err)
	}
	driver, err := appconfig.OpenDatabase(ctx.Context(), cfg.GetData().GetDatabase())
	if err != nil {
		return nil, nil, err
	}
	if err = runner.Check(ctx.Context(), driver.DB()); err != nil {
		return nil, nil, errors.Join(err, driver.Close())
	}
	l := ctx.NewLoggerHelper("ent/data/admin-service")
	client := ent.NewClient(ent.Driver(&auditDriver{driver}), ent.Log(func(a ...any) {
		l.Debug(context.Background(), fmt.Sprint(a...))
	}))
	result := entCrud.NewEntClient(client, driver)
	return result, func() {
		if err := result.Close(); err != nil {
			l.Errorf(context.Background(), "close Ent client: %v", err)
		}
	}, nil
}
