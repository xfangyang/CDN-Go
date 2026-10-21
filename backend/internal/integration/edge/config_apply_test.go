//go:build integration

package edge_test

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// M3-04: reach the real master/Agent fixture without importing across Go internal boundaries.
func TestM304AgentConfigurationApply(t *testing.T) {
	repo, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "go", "-C", filepath.Join(repo, "backend"), "test", "-tags=integration,agent_integration", "-race", "-p", "1", "-count=1", "-run", "^TestM304LinuxAgentConfigurationPublication$", "-timeout=4m", "-v", "./app/admin/service/internal/server")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("M3-04 production master/Agent apply: %v\n%s", err, output)
	}
	t.Log(string(output))
}
