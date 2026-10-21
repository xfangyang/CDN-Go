package buildscripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// M0-09 / M3-02：两模块都逐包检查，不漏测、不吞错。 / Discovery and package failures fail closed.
func TestM009IntegrationGateFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, packages, listError, failAgent string
		calls                                int
		success                              bool
	}{
		{"all packages", "example.invalid/first\nexample.invalid/last", "", "", 4, true},
		{"failed package", "example.invalid/first\nexample.invalid/fail\nexample.invalid/last", "", "", 2, false},
		{"failed discovery", "example.invalid/first", "1", "", 0, false},
		{"empty discovery", "", "", "", 0, false},
		{"failed Agent discovery", "example.invalid/first\nexample.invalid/last", "", "list", 2, false},
		{"failed Agent package", "example.invalid/first\nexample.invalid/last", "", "test", 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := t.TempDir()
			log := filepath.Join(directory, "calls")
			scriptFile(t, filepath.Join(directory, "go"), `#!/bin/sh
set -eu
is_agent=
case "$2" in */agent) is_agent=1;; esac
if [ "$3" = list ]; then
 [ -z "$TEST_GATE_LIST_ERROR" ] || exit 4
 if [ -n "$is_agent" ] && [ "$TEST_GATE_FAIL_AGENT" = list ]; then exit 4; fi
 printf '%s\n' "$TEST_GATE_PACKAGES"
 exit 0
fi
printf '%s\n' "$*" >> "$TEST_GATE_CALLS"
if [ -n "$is_agent" ] && [ "$TEST_GATE_FAIL_AGENT" = test ]; then exit 5; fi
for item do package=$item; done
[ "$package" != example.invalid/fail ]
`)
			command := exec.Command("sh", filepath.Join(repoRoot(t), "scripts/check-integration.sh"))
			command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "TEST_GATE_CALLS="+log,
				"TEST_GATE_PACKAGES="+tc.packages, "TEST_GATE_LIST_ERROR="+tc.listError, "TEST_GATE_FAIL_AGENT="+tc.failAgent)
			output, err := command.CombinedOutput()
			if tc.success {
				require.NoError(t, err, string(output))
			} else {
				require.Error(t, err, string(output))
			}
			raw, err := os.ReadFile(log)
			if tc.calls == 0 {
				require.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			calls := strings.Split(strings.TrimSpace(string(raw)), "\n")
			require.Len(t, calls, tc.calls)
			for _, call := range calls {
				require.Contains(t, call, "test -tags=integration -p 1 -count=1 example.invalid/")
			}
			if tc.success {
				require.Contains(t, calls[0], filepath.Join(repoRoot(t), "backend"))
				require.Contains(t, calls[2], filepath.Join(repoRoot(t), "agent"))
			} else if tc.failAgent != "" {
				require.NotContains(t, string(raw), filepath.Join(repoRoot(t), "agent")+" test -tags=integration -p 1 -count=1 example.invalid/last")
			} else {
				require.NotContains(t, string(raw), "example.invalid/last")
			}
		})
	}
}
