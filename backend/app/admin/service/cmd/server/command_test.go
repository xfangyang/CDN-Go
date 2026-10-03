package main

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

// M0-05：迁移只调用专用函数，不进入完整装配或 daemon。 / Migrations invoke only their dedicated function, never application or daemon wiring.
func TestM005MigrationCommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		fail bool
	}{
		{"long flag", []string{"migrate", "--conf", "/fake-test-config"}, false},
		{"short inherited flag", []string{"-c", "/fake-test-config", "migrate"}, false},
		{"daemon rejected", []string{"migrate", "--daemon"}, true},
		{"extra arguments rejected", []string{"migrate", "unexpected"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			root := bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), func(*cobra.Command, []string) error {
				t.Fatal("migration entered application wiring")
				return nil
			})
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.AddCommand(newMigrationCommand(func(ctx context.Context, path string) error {
				called = true
				require.NoError(t, ctx.Err())
				require.Equal(t, "/fake-test-config", path)
				return nil
			}))
			root.SetArgs(tc.args)
			err := root.Execute()
			if tc.fail {
				require.Error(t, err)
				require.False(t, called)
			} else {
				require.NoError(t, err)
				require.True(t, called)
			}
		})
	}
}

// M0-05：失败和取消传回调用方，命令退出失败。 / Failures and cancellation propagate to the process exit result.
func TestM005MigrationCommandFailure(t *testing.T) {
	want := errors.New("test-only migration failure")
	root := bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), nil)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.AddCommand(newMigrationCommand(func(context.Context, string) error { return want }))
	root.SetArgs([]string{"migrate"})
	require.ErrorIs(t, root.Execute(), want)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root = bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), nil)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.AddCommand(newMigrationCommand(func(ctx context.Context, _ string) error { return ctx.Err() }))
	root.SetArgs([]string{"migrate"})
	require.ErrorIs(t, root.ExecuteContext(ctx), context.Canceled)
}
