package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/licenseclient"
	"github.com/spf13/cobra"
)

// 安装脚本在启动服务前后调用的一次性命令（§15.2）。 / One-shot commands used by the master installer.

type licenseActivator func(ctx context.Context, path, code string) (*pb.MasterLicenseStatus, error)

func registerInstallCommands(root *cobra.Command) {
	root.AddCommand(newLicenseCommand(runLicenseActivate), newESCommand(runESInit))
}

// readActivationCode takes the code from standard input only, so it never shows up
// in a process list or shell history. / 激活码只从标准输入读取。
func readActivationCode(in io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(in, 256))
	defer clear(raw)
	if err != nil {
		return "", fmt.Errorf("read the activation code from standard input: %w", err)
	}
	code := strings.TrimSpace(string(raw))
	if code == "" || len(code) > 128 || strings.ContainsAny(code, "\r\n") {
		return "", errors.New("standard input must hold exactly one activation code")
	}
	return code, nil
}

func newLicenseCommand(activate licenseActivator) *cobra.Command {
	license := &cobra.Command{Use: "license", Short: "Manage this master's license", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return errors.New("select license activate") },
	}
	license.AddCommand(&cobra.Command{Use: "activate", Short: "Activate with the code read from standard input", Args: cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := cmd.Flags().GetString("conf")
			if err != nil {
				return err
			}
			code, err := readActivationCode(cmd.InOrStdin())
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			status, err := activate(ctx, path, code)
			if err != nil {
				return err
			}
			runtime := status.GetRuntime()
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"mode": runtime.GetMode().String(), "writable": runtime.GetWritable()})
		}})
	return license
}

func runLicenseActivate(ctx context.Context, path, code string) (status *pb.MasterLicenseStatus, err error) {
	cfg, err := appconfig.Load(path, "CDN_MASTER")
	if err != nil {
		return nil, err
	}
	address := os.Getenv("CDN_MASTER_LICENSE_URL")
	if address == "" {
		return nil, errors.New("CDN_MASTER_LICENSE_URL is required")
	}
	keys, err := appconfig.MasterKeyring()
	if err != nil {
		return nil, err
	}
	key, err := licenseclient.BuildKey()
	if err != nil {
		return nil, err
	}
	transport, err := licenseclient.Transport(os.Getenv("CDN_MASTER_LICENSE_CA_FILE"))
	if err != nil {
		return nil, err
	}
	remote, err := licenseclient.New(address, 10*time.Second, key, transport, false)
	if err != nil {
		return nil, err
	}
	defer remote.Close()
	driver, err := appconfig.OpenDatabase(ctx, cfg.GetData().GetDatabase())
	if err != nil {
		return nil, err
	}
	client := ent.NewClient(ent.Driver(driver))
	defer func() { err = errors.Join(err, client.Close()) }()
	runner, err := appconfig.MigrationRunner("CDN_MASTER", migrations.Files)
	if err != nil {
		return nil, err
	}
	if err = runner.Check(ctx, driver.DB()); err != nil {
		return nil, err
	}
	repo := data.NewLicenseRuntimeRepo(client, keys, key, licenseclient.MachineCode, cfg.GetData().GetDatabase().GetDriver(), address)
	if err = repo.Initialize(ctx); err != nil {
		return nil, err
	}
	usecase := &biz.LicenseUsecase{Repository: repo, Remote: remote, Machine: licenseclient.MachineCode, Version: version}
	return usecase.Contact(ctx, code, true)
}

func newESCommand(initialize func(context.Context) error) *cobra.Command {
	command := &cobra.Command{Use: "es", Short: "Prepare the log database", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return errors.New("select es init") },
	}
	command.AddCommand(&cobra.Command{Use: "init", Short: "Create index templates, lifecycle policy and data streams; safe to repeat", Args: cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if err := initialize(ctx); err != nil {
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "ES_READY")
			return err
		}})
	return command
}

func runESInit(ctx context.Context) error {
	client, err := esx.FromEnvironment()
	if err != nil {
		return err
	}
	if client == nil {
		return errors.New("CDN_MASTER_ES_URL is required")
	}
	defer client.Close()
	if err = client.Ensure(ctx); err != nil {
		return err
	}
	return client.EnsureNodeLogStreams(ctx)
}
