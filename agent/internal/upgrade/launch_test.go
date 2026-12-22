package upgrade

import (
	"cdn-go/agent/internal/config"
	"cdn-go/pkg/agentupgrade"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// R-NODE-07: a recovery unit that systemd gave up on is cleared before it is started again.
func TestM308LaunchClearsAGivenUpRecoveryUnit(t *testing.T) {
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	fake := "#!/bin/sh\necho \"${0##*/} $1\" >> " + calls + "\nif [ \"$1\" = show ]; then echo loaded; fi\n"
	for _, name := range []string{"systemctl", "systemd-run"} {
		must(t, os.WriteFile(filepath.Join(bin, name), []byte(fake), 0700))
	}
	t.Setenv("PATH", bin)
	j := &Journal{Phase: "PREPARED", Payload: agentupgrade.Payload{TargetID: 2}}
	must(t, Launch(t.Context(), config.Config{Root: t.TempDir()}, j))
	raw, e := os.ReadFile(calls)
	must(t, e)
	if got := strings.TrimSpace(string(raw)); got != "systemctl reset-failed\nsystemctl show\nsystemctl start" {
		t.Fatal(got)
	}
}
