package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

func TestM208KeyCommandsOnlyInvokeMaintenance(t *testing.T) {
	for _, tc := range []struct {
		args         []string
		action       string
		batch, limit int
	}{
		{[]string{"keys", "status", "--conf", "/test-only/configs"}, "status", 100, 0},
		{[]string{"-c", "/test-only/configs", "keys", "reencrypt", "--batch-size", "1", "--max-batches", "2"}, "reencrypt", 1, 2},
		{[]string{"keys"}, "", 0, 0},
		{[]string{"keys", "status", "extra"}, "", 0, 0},
		{[]string{"keys", "status", "--daemon"}, "", 0, 0},
		{[]string{"keys", "reencrypt", "--batch-size", "0"}, "", 0, 0},
		{[]string{"keys", "reencrypt", "--batch-size", "1001"}, "", 0, 0},
		{[]string{"keys", "reencrypt", "--max-batches", "-1"}, "", 0, 0},
	} {
		t.Run(tc.action+" "+strings.Join(tc.args, " "), func(t *testing.T) {
			var output bytes.Buffer
			root := bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), func(*cobra.Command, []string) error {
				t.Fatal("key maintenance entered API/task/daemon wiring")
				return nil
			})
			root.SetOut(&output)
			root.SetErr(&output)
			called := false
			root.AddCommand(newKeysCommand(func(ctx context.Context, path, action string, batch, limit int) (biz.RotationProgress, error) {
				called = true
				require.NoError(t, ctx.Err())
				require.Equal(t, "/test-only/configs", path)
				require.Equal(t, tc.action, action)
				require.Equal(t, tc.batch, batch)
				require.Equal(t, tc.limit, limit)
				return biz.RotationProgress{TargetKeyID: "test-only-new", Rewritten: 2}, nil
			}))
			root.SetArgs(tc.args)
			err := root.Execute()
			if tc.action == "" {
				require.Error(t, err)
				require.False(t, called)
			} else {
				require.NoError(t, err)
				require.True(t, called)
				var p biz.RotationProgress
				require.NoError(t, json.Unmarshal(output.Bytes(), &p))
				require.Equal(t, uint64(2), p.Rewritten)
			}
		})
	}
}

func TestM208KeyCommandPropagatesCancellation(t *testing.T) {
	root := bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), nil)
	root.SilenceErrors, root.SilenceUsage = true, true
	root.AddCommand(newKeysCommand(func(ctx context.Context, _, _ string, _, _ int) (biz.RotationProgress, error) {
		return biz.RotationProgress{}, ctx.Err()
	}))
	root.SetArgs([]string{"keys", "reencrypt"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, root.ExecuteContext(ctx), context.Canceled)
	root = bootstrap.NewRootCmd(bootstrap.NewCommandFlags(), nil)
	root.SilenceErrors, root.SilenceUsage = true, true
	want := errors.New("TEST ONLY storage unavailable")
	root.AddCommand(newKeysCommand(func(context.Context, string, string, int, int) (biz.RotationProgress, error) {
		return biz.RotationProgress{}, want
	}))
	root.SetArgs([]string{"keys", "status"})
	require.ErrorIs(t, root.Execute(), want)
}
