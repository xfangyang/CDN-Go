package esfirewall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func fixtureDriver(t *testing.T, script string) string {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, e)
	path := filepath.Join(root, "TEST ONLY fixed adapter")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0700))
	return path
}

func TestM307FirewallCanonicalDesiredAndActualAdapterReadback(t *testing.T) {
	desired, e := NewDesired([]string{"192.0.2.2", "2001:0db8::1", "192.0.2.1", "192.0.2.2", "::ffff:192.0.2.1"})
	require.NoError(t, e)
	require.Equal(t, []string{"192.0.2.1", "192.0.2.2", "2001:db8::1"}, desired.SourceIPs)
	response := struct {
		Desired
		Readback bool `json:"readback"`
	}{desired, true}
	raw, e := json.Marshal(response)
	require.NoError(t, e)
	path := fixtureDriver(t, "cat >/dev/null\n[ -z \"$TEST_ONLY_SECRET_ENV\" ] || exit 9\nprintf '%s\\n' '"+string(raw)+"'\n")
	t.Setenv("TEST_ONLY_SECRET_ENV", "TEST_ONLY_MUST_NOT_REACH_ADAPTER")
	require.NoError(t, (Driver{Path: path}).Apply(t.Context(), desired))
	for _, ip := range []string{"192.0.2.0/24", "", "0.0.0.0", "ff02::1", "fe80::1%eth0", "TEST_ONLY_INVALID"} {
		_, e := NewDesired([]string{ip})
		require.Error(t, e)
	}
}

func TestM307FirewallRejectsUntrustedProgramAndUnconfirmedOutput(t *testing.T) {
	desired, e := NewDesired([]string{"127.0.0.1"})
	require.NoError(t, e)
	for _, output := range []string{`{}`, `{"readback":false}`, `{"readback":true,"port":22}`, `{"readback":true,"extra":"TEST_ONLY"}`, `{}` + "\n" + `{}`} {
		path := fixtureDriver(t, "cat >/dev/null\nprintf '%s\\n' '"+output+"'\n")
		require.ErrorContains(t, (Driver{Path: path}).Apply(t.Context(), desired), "READBACK_MISMATCH")
	}
	path := fixtureDriver(t, "printf 'TEST_ONLY_SECRET_STDERR' >&2\nexit 9\n")
	e = (Driver{Path: path}).Apply(t.Context(), desired)
	require.ErrorContains(t, e, "ES_FIREWALL_DRIVER_FAILED")
	require.NotContains(t, e.Error(), "TEST_ONLY_SECRET_STDERR")
	require.Error(t, (Driver{Path: "relative/TEST_ONLY"}).Apply(t.Context(), desired))
	require.NoError(t, os.Chmod(path, 0777))
	require.ErrorContains(t, (Driver{Path: path}).Apply(t.Context(), desired), "UNTRUSTED")
	require.NoError(t, os.Chmod(path, 0700))
	require.NoError(t, os.Symlink(path, path+"-link"))
	require.ErrorContains(t, (Driver{Path: path + "-link"}).Apply(t.Context(), desired), "UNTRUSTED")
	require.NoError(t, os.Chmod(filepath.Dir(path), 0777))
	require.ErrorContains(t, (Driver{Path: path}).Apply(t.Context(), desired), "UNTRUSTED")
	require.NoError(t, os.Chmod(filepath.Dir(path), 0700))
	desired.SHA256 = strings.Repeat("0", 64)
	require.ErrorContains(t, (Driver{Path: path}).Apply(t.Context(), desired), "DESIRED_INVALID")
}

func TestM307FirewallDriverHasBoundedRuntimeAndOutput(t *testing.T) {
	desired, e := NewDesired([]string{"127.0.0.1"})
	require.NoError(t, e)
	path := fixtureDriver(t, "exec sleep 3\n")
	started := time.Now()
	require.Error(t, (Driver{Path: path, Timeout: 10 * time.Millisecond}).Apply(context.Background(), desired))
	require.Less(t, time.Since(started), time.Second)
	var output boundedOutput
	_, e = output.Write(make([]byte, 4<<20+1))
	require.Error(t, e)
}

func TestM307FirewallKillsInheritedPipeChildProcessGroup(t *testing.T) {
	desired, e := NewDesired([]string{"127.0.0.1"})
	require.NoError(t, e)
	root, e := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, e)
	childPath := filepath.Join(root, "child.pid")
	path := fixtureDriver(t, "sleep 60 &\nprintf '%s' \"$!\" > '"+childPath+"'\nwait\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- (Driver{Path: path, Timeout: 2 * time.Second}).Apply(ctx, desired) }()
	require.Eventually(t, func() bool { _, e := os.Stat(childPath); return e == nil }, time.Second, 10*time.Millisecond)
	started := time.Now()
	cancel()
	require.Error(t, <-done)
	require.Less(t, time.Since(started), time.Second, "an inherited stdout pipe must not hold the inventory lock")
	raw, e := os.ReadFile(childPath)
	require.NoError(t, e)
	pid, e := strconv.Atoi(string(raw))
	require.NoError(t, e)
	require.Eventually(t, func() bool { return processGone(pid) }, time.Second, 10*time.Millisecond, "adapter child must not remain alive after cancellation")
}

func TestM307FirewallDeploymentModeDefaultsExternal(t *testing.T) {
	t.Setenv("CDN_MASTER_ES_FIREWALL_MODE", "")
	t.Setenv("CDN_MASTER_ES_FIREWALL_MASTER_IPS", "127.0.0.1, ::1\n192.0.2.1")
	c := FromEnvironment()
	require.Equal(t, External, c.Mode)
	require.Equal(t, []string{"127.0.0.1", "::1", "192.0.2.1"}, c.MasterIPs)
}

// processGone treats a zombie as gone: in containers whose PID 1 does not reap
// orphans, a killed child stays in the process table as state Z.
func processGone(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return true
	}
	raw, e := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if e != nil {
		return false
	}
	end := strings.LastIndexByte(string(raw), ')')
	return end > 0 && end+2 < len(raw) && raw[end+2] == 'Z'
}
