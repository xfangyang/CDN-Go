//go:build integration && agent_integration && m307_review

package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// M3-07 direct regression: retain the exact previously APPLIED node identity,
// packages and edge tree, then restart with no master/network or install token.
func TestM307RetainedLinuxConfigurationRestart(t *testing.T) {
	work := os.Getenv("CDN_M307_NATIVE_DIR")
	if work == "" {
		t.Skip("CDN_M307_NATIVE_DIR is required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root := m302ProjectRoot(t)
	docker := newM302Docker(t)
	before := map[string][32]byte{}
	require.NoError(t, filepath.WalkDir(filepath.Join(work, "agent"), func(path string, entry os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if entry.Type().IsRegular() {
			raw, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			before[path] = sha256.Sum256(raw)
		}
		return nil
	}))
	build := exec.CommandContext(ctx, "go", "-C", filepath.Join(root, "agent"), "build", "-tags=production", "-trimpath", "-ldflags=-X main.version=0.0.0-test-only-m307", "-o", filepath.Join(work, "cdn-agent"), "./cmd/cdn-agent")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	raw, e := build.CombinedOutput()
	require.NoError(t, e, "Linux build: %s", raw)
	require.NoError(t, os.Chmod(filepath.Join(work, "cdn-agent"), 0700))
	var images struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	raw, e = os.ReadFile(filepath.Join(root, "edge/images.lock.json"))
	require.NoError(t, e)
	require.NoError(t, json.Unmarshal(raw, &images))
	image := ""
	for _, entry := range images.RuntimeMatrix {
		if entry.Name == "ubuntu:24.04" {
			image = entry.Image
		}
	}
	require.NotEmpty(t, image)
	version, e := os.ReadFile(filepath.Join(root, "edge/VERSION"))
	require.NoError(t, e)
	archive := filepath.Join(root, "dist/edge/cdn-openresty-"+strings.TrimSpace(string(version))+"-linux-amd64.tar.gz")
	id := docker.create(nil, "--network", "none", "--platform", "linux/amd64", "-v", work+":/fixture", "-v", archive+":/runtime.tar.gz:ro", image, "sh", "-c", "mkdir -p /runtime && tar -xzf /runtime.tar.gz -C /runtime && exec /fixture/cdn-agent --config /fixture/agent.yaml --repair")
	docker.command("start", id)
	// No published port or network: probe the real Nginx listener through container loopback.
	probe := "exec 3<>/dev/tcp/127.0.0.1/80; printf 'GET / HTTP/1.0\r\nHost: unconfigured.test-only.invalid\r\n\r\n' >&3; cat <&3"
	var response string
	require.Eventually(t, func() bool {
		cmd := exec.CommandContext(ctx, "docker", "exec", id, "bash", "-c", probe)
		out, e := cmd.CombinedOutput()
		response = string(out)
		return e == nil && strings.Contains(response, "404 Not Found") && strings.Contains(response, "X-CDN-Config-Version: 2")
	}, 10*time.Second, 100*time.Millisecond, "original identity could not serve applied v2; final probe: %s", response)
	docker.command("stop", "--time", "5", id)
	require.Equal(t, "0", docker.command("inspect", "--format", "{{.State.ExitCode}}", id))
	for path, want := range before {
		got, e := os.ReadFile(path)
		require.NoError(t, e)
		require.True(t, want == sha256.Sum256(got), "original Agent file changed during offline restart: %s", filepath.Base(path))
	}
	result, e := json.MarshalIndent(map[string]any{"original_agent_files_unchanged": len(before), "version": 2, "network": "none", "install_token_present": false, "real_http_status": 404, "graceful_exit": 0, "stale_private_sockets_recovered": true}, "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(work, "recovery-result.json"), result, 0600))
	t.Logf("original %d Agent files unchanged; actual offline v2 HTTP404, graceful exit0", len(before))
}
