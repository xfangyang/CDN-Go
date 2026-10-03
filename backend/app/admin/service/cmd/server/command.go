package main

import (
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/appconfig"
	"context"
	"github.com/spf13/cobra"
)

// registerMigrationCommand 沿用 bootstrap 参数，迁移不进入应用装配。 / Reuse bootstrap flags while keeping migrations outside application wiring.
func registerMigrationCommand(root *cobra.Command) {
	root.Use = "cdn-master"
	root.AddCommand(newMigrationCommand(runMigrations))
}

func newMigrationCommand(run func(context.Context, string) error) *cobra.Command {
	return appconfig.MigrationCommand(run)
}

func runMigrations(ctx context.Context, path string) error {
	return appconfig.RunMigrations(ctx, path, "CDN_MASTER", migrations.Files)
}
