//go:build integration

package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Run the production master and independent Linux binary together without importing Go internal packages.
// 实际验收在主控测试包装配，以共享真实事务和监听器；Agent 模块门禁必须实际执行它。
func TestM302RealLinuxAgentAndMaster(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate Agent integration sources")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	if _, err := os.Stat(filepath.Join(root, "backend/go.mod")); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "go", "-C", filepath.Join(root, "backend"), "test", "-tags=integration,agent_integration", "-race", "-p", "1", "-count=1", "-run", "^TestM302LinuxAgentLostRegistrationResponseAndRecovery$", "-timeout=4m", "-v", "./app/admin/service/internal/server")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("real master/Agent acceptance failed: %v\n%s", err, output)
	}
	t.Log(string(output))
}
