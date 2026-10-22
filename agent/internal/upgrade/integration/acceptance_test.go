//go:build integration

package integration_test

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// R-NODE-07: keep the real rolling-upgrade acceptance in the normal Agent integration gate.
func TestM308RealLinuxUpgradeAndRecovery(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("Agent upgrade integration sources unavailable")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../../.."))
	command := exec.CommandContext(t.Context(), "go", "-C", filepath.Join(root, "backend"), "test", "-tags=integration,agent_integration", "-race", "-p", "1", "-count=1", "-run", "^TestM308LinuxAgentUpgradeRecovery$", "-timeout=9m", "-v", "./app/admin/service/internal/server")
	raw, e := command.CombinedOutput()
	if e != nil {
		t.Fatalf("real Agent upgrade acceptance failed: %v\n%s", e, raw)
	}
	t.Log(string(raw))
}
