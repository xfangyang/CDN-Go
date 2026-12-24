package appconfig

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

const runtimeModeKey = "cdn-go.runtime-mode"

// RuntimeMode 返回显式选择的进程模式。 / RuntimeMode returns the explicitly selected process mode.
func RuntimeMode(ctx *bootstrap.Context) string {
	value, _ := ctx.GetValue(runtimeModeKey)
	mode, _ := value.(string)
	return mode
}

// RegisterVersion makes --version print only the stamped release version. / §15.7
func RegisterVersion(root *cobra.Command, version string) {
	root.Version = version
	root.SetVersionTemplate("{{.Version}}\n")
}

// RegisterRuntimeCommands 复用 bootstrap 初始化，同时禁止隐式启动全部服务。 / Reuse bootstrap initialization without implicitly starting all services.
func RegisterRuntimeCommands(root *cobra.Command, ctx *bootstrap.Context) {
	run := root.RunE
	root.PersistentPreRunE = rejectRuntimeDaemon
	root.Args = cobra.NoArgs
	root.RunE = func(*cobra.Command, []string) error {
		return fmt.Errorf("select a subcommand: api, task, or migrate")
	}
	for _, mode := range []string{"api", "task"} {
		root.AddCommand(&cobra.Command{
			Use:               mode,
			Args:              cobra.NoArgs,
			PersistentPreRunE: rejectRuntimeDaemon,
			RunE: func(cmd *cobra.Command, args []string) error {
				if run == nil {
					return fmt.Errorf("runtime bootstrap is not configured")
				}
				path, err := cmd.Flags().GetString("conf")
				if err != nil {
					return err
				}
				// 必须早于上游加载，否则坏文件的全文会进日志。 / Must precede upstream loading, which logs bad files in full.
				if err = checkRuntimeConfig(path, ctx); err != nil {
					return err
				}
				ctx.SetValue(runtimeModeKey, mode)
				return run(cmd, args)
			},
		})
	}
}

func rejectRuntimeDaemon(cmd *cobra.Command, _ []string) error {
	daemon, err := cmd.Flags().GetBool("daemon")
	if err != nil {
		return err
	}
	if daemon {
		return fmt.Errorf("--daemon is unsupported; supervise the selected process externally")
	}
	return nil
}
