package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/migrate"
)

// registerMigrationCommand 沿用 bootstrap 的参数解析，迁移不进入应用装配。 / Reuse bootstrap flags while keeping migrations outside application wiring.
func registerMigrationCommand(root *cobra.Command) {
	root.Use = "cdn-master"
	root.AddCommand(newMigrationCommand(runMigrations))
}

func newMigrationCommand(run func(context.Context, string) error) *cobra.Command {
	return &cobra.Command{
		Use: "migrate", Short: "Apply embedded PostgreSQL migrations atomically", Args: cobra.NoArgs,
		// 迁移不进入上游 daemon 初始化。 / Migrations never enter the upstream daemon initializer.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			daemon, err := cmd.Flags().GetBool("daemon")
			if err != nil {
				return err
			}
			if daemon {
				return fmt.Errorf("migrate cannot run as a daemon")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := cmd.Flags().GetString("conf")
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return run(ctx, path)
		},
	}
}

func runMigrations(ctx context.Context, path string) (resultErr error) {
	runner, err := migrate.New(migrations.Files)
	if err != nil {
		return fmt.Errorf("validate embedded master migrations: %w", err)
	}
	cfg, err := appconfig.Load(path, "CDN_MASTER")
	if err != nil {
		return err
	}
	driver, err := appconfig.OpenDatabase(ctx, cfg.GetData().GetDatabase())
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, driver.Close()) }()
	return runner.Apply(ctx, driver.DB())
}
