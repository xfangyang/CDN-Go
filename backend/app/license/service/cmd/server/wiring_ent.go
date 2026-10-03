package main

import (
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/app/license/service/migrations"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/migrate"
	"errors"
	"github.com/go-kratos/kratos/v2"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

// initApp 手写装配独立授权中心，不构造主控仓储或播种。 / Wire the independent license service without master repositories or seeds.
func initApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	// GetConfig 返回副本，环境覆盖与连接构造必须使用同一份配置。 / GetConfig returns a copy; use the same configuration for overrides and connection construction.
	cfg := ctx.GetConfig()
	appconfig.ApplyEnvironment(cfg, "CDN_LICENSE")
	runner, err := migrate.New(migrations.Files)
	if err != nil {
		return nil, nil, err
	}
	driver, err := appconfig.OpenDatabase(ctx.Context(), cfg.GetData().GetDatabase())
	if err != nil {
		return nil, nil, err
	}
	if err = runner.Check(ctx.Context(), driver.DB()); err != nil {
		return nil, nil, errors.Join(err, driver.Close())
	}
	httpServer, err := server.NewRestServer(ctx, service.NewHealthService())
	if err != nil {
		return nil, nil, errors.Join(err, driver.Close())
	}
	cleanup := func() {
		if err := driver.Close(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close license database", "error", err)
		}
	}
	return bootstrap.NewApp(ctx, httpServer), cleanup, nil
}
