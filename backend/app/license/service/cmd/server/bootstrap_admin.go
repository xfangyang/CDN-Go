package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/migrations"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/routepolicy"

	"github.com/spf13/cobra"
)

// M1-09：安装和启动共用 Go 播种，不运行 HTTP、Redis 或 SQL 种子脚本。
// Installation and startup share idempotent Go seeds without opening a listener.
func bootstrapLicense(ctx context.Context, repo *data.AdminRepo, registry *routepolicy.Registry) (key []byte, err error) {
	path := os.Getenv("CDN_LICENSE_INITIAL_ADMIN_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/initial-license-admin.txt"
	}
	key, err = repo.Initialize(ctx, registry, path)
	if err != nil {
		return nil, err
	}
	sensitive := key
	defer func() {
		if err != nil {
			clear(sensitive)
			key = nil
		}
	}()
	if err = repo.InitializeStore(ctx, registry); err != nil {
		return nil, err
	}
	if err = repo.InitializeReleases(ctx, registry); err != nil {
		return nil, err
	}
	if err = repo.InitializeActivation(ctx, registry); err != nil {
		return nil, err
	}
	if err = repo.SyncBindings(ctx, registry, assets.OpenAPI); err != nil {
		return nil, err
	}
	if err = repo.SyncMenus(ctx); err != nil {
		return nil, err
	}
	return key, nil
}

func initializeCommand() *cobra.Command {
	command := appconfig.MigrationCommand(runInitialize)
	command.Use = "initialize"
	command.Short = "Initialize license identities idempotently without starting services"
	return command
}

func runInitialize(parent context.Context, path string) (resultErr error) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := appconfig.Load(path, "CDN_LICENSE")
	if err != nil {
		return err
	}
	driver, err := appconfig.OpenDatabase(ctx, cfg.GetData().GetDatabase())
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, driver.Close()) }()
	runner, err := appconfig.MigrationRunner("CDN_LICENSE", migrations.Files)
	if err != nil {
		return err
	}
	if err = runner.Check(ctx, driver.DB()); err != nil {
		return err
	}
	keys, err := appconfig.LicenseKeyring()
	if err != nil {
		return err
	}
	repositories, err := data.New(driver, keys)
	if err != nil {
		return err
	}
	registry, err := server.FullRouteRegistry()
	if err != nil {
		return err
	}
	key, err := bootstrapLicense(ctx, data.NewAdminRepo(repositories), registry)
	clear(key)
	return err
}
