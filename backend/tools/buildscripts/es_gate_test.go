package buildscripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// M0-10 / U-006：ES 入口缺失或验证失败时完整门禁必须失败。
// A missing or failing ES gate must never yield a successful full-gate conclusion.
func TestM010FullGateRequiresES(t *testing.T) {
	for _, mode := range []string{"missing", "failure", "success"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0700))
			script, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts/check-full.sh"))
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts/check-full.sh"), script, 0700))
			scriptFile(t, filepath.Join(dir, "make"), "#!/bin/sh\nexit 0\n")
			scriptFile(t, filepath.Join(dir, "go"), "#!/bin/sh\nexit 0\n")
			if mode != "missing" {
				body := "#!/bin/sh\nexit 0\n"
				if mode == "failure" {
					body = "#!/bin/sh\nexit 7\n"
				}
				scriptFile(t, filepath.Join(dir, "scripts/check-es-probe.sh"), body)
			}
			cmd := exec.Command("sh", filepath.Join(dir, "scripts/check-full.sh"))
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
			output, err := cmd.CombinedOutput()
			if mode == "success" {
				require.NoError(t, err, string(output))
				require.True(t, strings.Contains(string(output), "ES/Filebeat 全部通过"))
			} else {
				require.Error(t, err)
				require.NotContains(t, string(output), "全部通过")
			}
		})
	}
}

// M0-10：不启动 Docker 即可验证权限退路和凭据脱敏。
// Check fallback boundaries and redaction without starting ES in the daily gate.
func TestM010ProbeUnit(t *testing.T) {
	command := exec.Command("python3", "-m", "unittest", "discover", "-s", filepath.Join(repoRoot(t), "deploy/dev/es-probe"), "-v")
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
}
