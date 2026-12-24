package main

import (
	"context"
	"fmt"
	"os"

	"github.com/go-kratos/kratos/v2"

	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	//_ "github.com/tx7do/kratos-bootstrap/config/consul"
	//_ "github.com/tx7do/kratos-bootstrap/config/etcd"
	//_ "github.com/tx7do/kratos-bootstrap/config/kubernetes"
	//_ "github.com/tx7do/kratos-bootstrap/config/nacos"
	//_ "github.com/tx7do/kratos-bootstrap/config/polaris"

	//_ "github.com/tx7do/kratos-bootstrap/logger/aliyun"
	//_ "github.com/tx7do/kratos-bootstrap/logger/fluent"
	//_ "github.com/tx7do/kratos-bootstrap/logger/logrus"
	//_ "github.com/tx7do/kratos-bootstrap/logger/tencent"
	//_ "github.com/tx7do/kratos-bootstrap/logger/zap"
	//_ "github.com/tx7do/kratos-bootstrap/logger/zerolog"

	//_ "github.com/tx7do/kratos-bootstrap/registry/consul"
	//_ "github.com/tx7do/kratos-bootstrap/registry/etcd"
	//_ "github.com/tx7do/kratos-bootstrap/registry/eureka"
	//_ "github.com/tx7do/kratos-bootstrap/registry/kubernetes"
	//_ "github.com/tx7do/kratos-bootstrap/registry/nacos"
	//_ "github.com/tx7do/kratos-bootstrap/registry/polaris"
	//_ "github.com/tx7do/kratos-bootstrap/registry/servicecomb"
	//_ "github.com/tx7do/kratos-bootstrap/registry/zookeeper"

	//_ "github.com/tx7do/kratos-bootstrap/tracer"

	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/serviceid"
	"github.com/spf13/cobra"
)

var version = "1.0.0"

// go build -ldflags "-X main.version=x.y.z"

// initApp 按显式子命令选择独立装配。 / Dispatch to independently wired process roles.
func initApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	switch appconfig.RuntimeMode(ctx) {
	case "api":
		return initAPIApp(ctx)
	case "task":
		return initTaskApp(ctx)
	default:
		return nil, nil, fmt.Errorf("explicit api or task mode is required")
	}
}

func runApp() error {
	ctx := bootstrap.NewContext(
		context.Background(),
		&conf.AppInfo{
			Project: serviceid.ProjectName,
			AppId:   serviceid.AdminService,
			Version: version,
		},
	)
	ctx.RegisterCustomConfig("storage", &cdnConf.StorageConfig{})
	ctx.RegisterCustomConfig("diagnostics", &cdnConf.DiagnosticsConfig{})
	ctx.RegisterCustomConfig("license", &cdnConf.MasterLicenseConfig{})
	ctx.RegisterCustomConfig("portal", &cdnConf.MasterPortalConfig{})
	return bootstrap.RunApp(ctx, appconfig.GuardInitApp(initApp), registerMigrationCommand, registerKeyCommands, registerInstallCommands, func(root *cobra.Command) {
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
