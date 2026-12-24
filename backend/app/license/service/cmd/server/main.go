package main

import (
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/serviceid"
	"context"
	"fmt"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"os"

	"github.com/spf13/cobra"
)

var version = "1.0.0"

func runApp() error {
	ctx := bootstrap.NewContext(context.Background(), &conf.AppInfo{Project: serviceid.ProjectName, AppId: serviceid.LicenseService, Version: version})
	return bootstrap.RunApp(ctx, appconfig.GuardInitApp(initApp), registerMigrationCommand, func(root *cobra.Command) {
		appconfig.RegisterRuntimeCommands(root, ctx)
		appconfig.RegisterVersion(root, version)
	})
}

func main() {
	if err := runApp(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
