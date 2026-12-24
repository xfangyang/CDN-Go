package buildscripts

import (
	"context"
	"github.com/stretchr/testify/require"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	return root
}
func scriptFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0755))
}
func runShell(t *testing.T, script string, env []string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-eu", "-c", script)
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	return string(output)
}

// M0-R1 / M3-02：精确构建两个服务和独立 Agent，不遍历 cmd 目录。 / No development tools ship.
func TestM0R1ReleaseOnlyBuildsServices(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0755))
	source, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts/build.sh"))
	require.NoError(t, err)
	scriptFile(t, filepath.Join(root, "scripts/build.sh"), string(source))
	mock := t.TempDir()
	logPath := filepath.Join(root, "calls")
	scriptFile(t, filepath.Join(mock, "go"), `#!/bin/sh
set -eu
if [ "$1" = env ]; then
 case "$2" in GOHOSTOS) echo linux;; GOHOSTARCH) echo amd64;; esac
 exit 0
fi
printf '%s\n' "$*" >> "$TEST_BUILD_CALLS"
if [ "$3" = run ]; then exit 0; fi
output=
while [ "$#" -gt 0 ]; do
 if [ "$1" = -o ]; then shift; output=$1; fi
 shift
done
[ -n "$output" ]
printf 'test-only service binary' > "$output"
`)
	runShell(t, `sh "$TEST_BUILD_ROOT/scripts/build.sh"`, []string{"TEST_BUILD_ROOT=" + root, "TEST_BUILD_CALLS=" + logPath, "PATH=" + mock + ":" + os.Getenv("PATH")})
	calls, err := os.ReadFile(logPath)
	require.NoError(t, err)
	require.Contains(t, string(calls), "./app/admin/service/cmd/server")
	require.Contains(t, string(calls), "./app/license/service/cmd/server")
	require.Contains(t, string(calls), "./cmd/cdn-agent")
	require.Contains(t, string(calls), "./cmd/cdn-monitor")
	require.NotContains(t, string(calls), "main.version")
	require.NotContains(t, string(calls), "cmd/...")
	require.NotContains(t, string(calls), "migrategen")
	entries, err := os.ReadDir(filepath.Join(root, "dist"))
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	require.Equal(t, []string{"cdn-agent", "cdn-license", "cdn-master", "cdn-monitor"}, names)

	// M9-05 / §15.7: a release build stamps one version into all four programs.
	require.NoError(t, os.Remove(logPath))
	environment := []string{"TEST_BUILD_ROOT=" + root, "TEST_BUILD_CALLS=" + logPath, "PATH=" + mock + ":" + os.Getenv("PATH")}
	runShell(t, `sh "$TEST_BUILD_ROOT/scripts/build.sh"`, append(environment, "VERSION=1.2.3"))
	calls, err = os.ReadFile(logPath)
	require.NoError(t, err)
	require.Equal(t, 4, strings.Count(string(calls), "-X main.version=1.2.3"), string(calls))
	for _, invalid := range []string{"-1", "1.2 3", `1;id`} {
		runShell(t, `! sh "$TEST_BUILD_ROOT/scripts/build.sh"`, append(environment, "VERSION="+invalid))
	}
}

// M0-R1：版本、替换和二进制摘要变化都使缓存失效。 / Cache checks detect wrong versions, module replacements and binary changes.
func TestM0R1ToolCacheValidation(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	binary := filepath.Join(dir, "tool")
	scriptFile(t, binary, "#!/bin/sh\nexit 0\n")
	mock := t.TempDir()
	scriptFile(t, filepath.Join(mock, "go"), `#!/bin/sh
printf '%s\n' "$TEST_BUILD_INFO"
`)
	base := []string{"TOOL_CACHE=" + filepath.Join(root, "scripts/tool-cache.sh"), "TEST_BINARY=" + binary, "PATH=" + mock + ":" + os.Getenv("PATH")}
	runShell(t, `. "$TOOL_CACHE"; stamp_binary "$TEST_BINARY" v1; cached_binary "$TEST_BINARY" v1; ! cached_binary "$TEST_BINARY" v2; printf changed >> "$TEST_BINARY"; ! cached_binary "$TEST_BINARY" v1`, base)
	for _, tc := range []struct {
		info  string
		valid bool
	}{
		{"path example.invalid/tool\nmod example.invalid v1.2.3 h1:test-only", true},
		{"path example.invalid/tool\nmod example.invalid v1.2.4 h1:test-only", false},
		{"path example.invalid/wrong\nmod example.invalid v1.2.3 h1:test-only", false},
		{"path example.invalid/tool\nmod example.invalid v1.2.3 h1:test-only\n=> ./modified", false},
	} {
		check := `installed_go_tool "$TEST_BINARY" example.invalid/tool v1.2.3`
		if !tc.valid {
			check = "! " + check
		}
		runShell(t, `. "$TOOL_CACHE"; `+check, append(base, "TEST_BUILD_INFO="+tc.info))
	}
}

// M0-R1：开发配置 SSE 与真实 REST 监听端口一致，独立库初始化被 Compose 挂载。 / Verify development SSE and independent database wiring.
func TestM0R1DevelopmentConfiguration(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "frontend/admin/vue-vben/apps/admin/.env.development"))
	require.NoError(t, err)
	require.Contains(t, string(raw), "VITE_GLOB_SSE_URL=http://localhost:7788/events")
	compose, err := os.ReadFile(filepath.Join(root, "deploy/dev/compose.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(compose), "./init-license-db.sql:/docker-entrypoint-initdb.d/10-license.sql:ro")
	init, err := os.ReadFile(filepath.Join(root, "deploy/dev/init-license-db.sql"))
	require.NoError(t, err)
	require.Contains(t, strings.ToUpper(string(init)), "CREATE DATABASE CDN_LICENSE")
	env, err := os.ReadFile(filepath.Join(root, "deploy/dev/.env.example"))
	require.NoError(t, err)
	require.Contains(t, string(env), "CDN_LICENSE_DATABASE_DSN=")
	require.Contains(t, string(env), "/cdn_license?sslmode=disable")
}
