package buildscripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// M0-09：包隔离不漏测、不吞错，包清单获取失败也不能成功。 / Isolation must neither omit packages nor swallow failures.
func TestM009IntegrationGateFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, packages, listError string
		calls                     int
		success                   bool
	}{
		{"all packages", "example.invalid/first\nexample.invalid/last", "", 2, true},
		{"failed package", "example.invalid/first\nexample.invalid/fail\nexample.invalid/last", "", 2, false},
		{"failed discovery", "example.invalid/first", "1", 0, false},
		{"empty discovery", "", "", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := t.TempDir()
			log := filepath.Join(directory, "calls")
			scriptFile(t, filepath.Join(directory, "go"), `#!/bin/sh
set -eu
if [ "$3" = list ]; then
 [ -z "$TEST_GATE_LIST_ERROR" ] || exit 4
 printf '%s\n' "$TEST_GATE_PACKAGES"
 exit 0
fi
printf '%s\n' "$*" >> "$TEST_GATE_CALLS"
for item do package=$item; done
[ "$package" != example.invalid/fail ]
`)
			command := exec.Command("sh", filepath.Join(repoRoot(t), "scripts/check-integration.sh"))
			command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "TEST_GATE_CALLS="+log,
				"TEST_GATE_PACKAGES="+tc.packages, "TEST_GATE_LIST_ERROR="+tc.listError)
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
			if !tc.success {
				require.NotContains(t, string(raw), "example.invalid/last")
			}
		})
	}
}
