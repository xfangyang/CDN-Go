package main

import (
	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/app/license/service/migrations"
	"cdn-go/pkg/appconfig"
	"errors"
	"fmt"
	"github.com/go-kratos/kratos/v2"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

// initApp 手写装配独立授权中心，不构造主控仓储或播种。 / Wire the independent license service without master repositories or seeds.
func initApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	mode := appconfig.RuntimeMode(ctx)
	if mode != "api" && mode != "task" {
		return nil, nil, fmt.Errorf("license runtime requires api or task mode")
	}
	// GetConfig 返回副本，环境覆盖与连接构造必须使用同一份配置。 / GetConfig returns a copy; use the same configuration for overrides and connection construction.
	cfg := ctx.GetConfig()
	appconfig.ApplyEnvironment(cfg, "CDN_LICENSE")
	runner, err := appconfig.MigrationRunner("CDN_LICENSE", migrations.Files)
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
	keys, err := appconfig.LicenseKeyring()
	if err != nil {
		return nil, nil, errors.Join(err, driver.Close())
	}
	repositories, err := data.New(driver, keys)
	if err != nil {
		return nil, nil, errors.Join(err, driver.Close())
	}
	cleanup := func() {
		if err := repositories.Close(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close license database", "error", err)
		}
	}
	if mode == "task" {
		// M0-08 仅建立生命周期骨架；邮件、清理和订单任务在 M1 注册。 / M0-08 establishes the lifecycle only; mail, cleanup and order jobs are registered in M1.
		ctx.GetLogger().Info(ctx.Context(), "license task ready; no licensing jobs are registered yet")
		return bootstrap.NewApp(ctx), cleanup, nil
	}
	httpServer, err := server.NewRestServer(ctx, service.NewHealthService(), assets.Web)
	if err != nil {
		return nil, nil, errors.Join(err, driver.Close())
	}
	return bootstrap.NewApp(ctx, httpServer), cleanup, nil
}
