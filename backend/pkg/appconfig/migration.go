package appconfig

import (
	"cdn-go/pkg/migrate"
	"context"
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"io/fs"
	"os"
	"os/signal"
	"syscall"
)

// MigrationCommand 共用参数与取消处理，跳过服务和 daemon 装配。 / Share flags and cancellation while skipping service and daemon wiring.
func MigrationCommand(run func(context.Context, string) error) *cobra.Command {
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

// RunMigrations 只加载当前服务配置并执行嵌入迁移。 / Load only this service's configuration and apply embedded migrations.
func RunMigrations(ctx context.Context, path, prefix string, source fs.FS) (resultErr error) {
	runner, err := migrate.New(source)
	if err != nil {
		return fmt.Errorf("validate embedded migrations: %w", err)
	}
	cfg, err := Load(path, prefix)
	if err != nil {
		return err
	}
	driver, err := OpenDatabase(ctx, cfg.GetData().GetDatabase())
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, driver.Close()) }()
	return runner.Apply(ctx, driver.DB())
}
