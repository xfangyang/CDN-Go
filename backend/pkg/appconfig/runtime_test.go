package appconfig

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

// M0-08：命令明确选择角色，无命令、额外参数或 daemon 都不能进入服务。 / Require an explicit role before invoking bootstrap.
func TestM008RuntimeCommands(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		mode string
	}{
		{"api", []string{"api", "-c", "/fake-config"}, "api"},
		{"task inherited flags", []string{"-c", "/fake-config", "task"}, "task"},
		{"missing command", nil, ""},
		{"root daemon", []string{"-d"}, ""},
		{"extra argument", []string{"api", "extra"}, ""},
		{"daemon", []string{"task", "--daemon"}, ""},
		{"unknown", []string{"unknown"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := bootstrap.NewContext(context.Background(), nil)
			flags := bootstrap.NewCommandFlags()
			called := false
			root := bootstrap.NewRootCmd(flags, func(*cobra.Command, []string) error {
				called = true
				require.Equal(t, tc.mode, RuntimeMode(ctx))
				require.Equal(t, "/fake-config", flags.Conf)
				return nil
			})
			RegisterRuntimeCommands(root, ctx)
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(tc.args)
			err := root.Execute()
			if tc.mode == "" {
				require.Error(t, err)
				require.False(t, called)
			} else {
				require.NoError(t, err)
				require.True(t, called)
			}
		})
	}
}

// M0-08：装配错误原样传播到退出结果。 / Propagate wiring failures to the process exit result.
func TestM008RuntimeFailure(t *testing.T) {
	want := errors.New("fake runtime failure")
	ctx := bootstrap.NewContext(context.Background(), nil)
	root := bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), func(*cobra.Command, []string) error { return want })
	RegisterRuntimeCommands(root, ctx)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"task"})
	require.ErrorIs(t, root.Execute(), want)
}
