//go:build integration

package es_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// M0-10 / §10.10：真实 Filebeat 写入、TLS、限定权限和清理；日常门禁不启动 ES。
// Exercise the real producer and server only in the explicitly requested full gate.
func TestM010ESFilebeat(t *testing.T) {
	if os.Getenv("CDN_CHECK_ES") != "1" {
		t.Skip("ES/Filebeat：未运行（需 make check-full）")
	}
	repo, err := filepath.Abs("../../../..")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "python3", filepath.Join(repo, "scripts/es-probe.py"), "all")
	command.Cancel = func() error { return command.Process.Signal(os.Interrupt) }
	command.WaitDelay = 30 * time.Second
	output, err := command.CombinedOutput()
	t.Log(string(output))
	require.NoError(t, err)
	require.Contains(t, string(output), "ES TLS + real Filebeat data streams + least-privilege negatives: PASS")
	require.Contains(t, string(output), "Removed this probe's containers, keys, certificate volume and data volume")
}
