package main

import (
	"cdn-go/app/license/service/migrations"
	"cdn-go/pkg/appconfig"
	"context"
	"github.com/spf13/cobra"
)

func registerMigrationCommand(root *cobra.Command) {
	root.Use = "cdn-license"
	root.AddCommand(appconfig.MigrationCommand(runMigrations))
	root.AddCommand(initializeCommand())
}

func runMigrations(ctx context.Context, path string) error {
	return appconfig.RunMigrations(ctx, path, "CDN_LICENSE", migrations.Files)
}
