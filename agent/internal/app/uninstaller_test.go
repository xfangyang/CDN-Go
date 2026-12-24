package app

import (
	"bytes"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/ownership"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// R-NODE-07: the uninstall program moves to the new version only once the upgrade
// is over, so a rolled back node keeps the program of the version it returned to.
func TestR_NODE_07_UninstallerFollowsConfirmedVersion(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	journal := filepath.Join(root, "install/ownership.json")
	write(journal, `{"schema":1,"owner":"TEST_ONLY_OWNER","files":{},"directories":{}}`)
	t.Setenv(ownership.Environment, journal)
	program := filepath.Join(root, "bin/uninstall.sh")
	write(program, "TEST_ONLY_INSTALLED_VERSION")
	if err := ownership.Record(program, false, false); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	upgradeJournal := func(phase string) {
		write(filepath.Join(root, "upgrades/active.json"), `{"schema":1,"node_id":7,"task_id":3,"revision":1,`+
			`"config_path":"/TEST_ONLY/agent.yaml","binary":"`+filepath.Join(root, "bin/cdn-agent")+`","phase":"`+phase+`",`+
			`"payload":{"batch_id":1,"target_id":1,"source":"0.8.6","version":"0.8.7","minimum":"0.8.0",`+
			`"name":"cdn-agent","manifest_sha256":"`+hash+`","sha256":"`+hash+`","size":1}}`)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var reported []error
	// The failing sample keeps the loop away from the master; ctx ends it after one turn.
	a := &App{Config: config.Config{Root: root, ManagedServices: true}, Version: "0.8.7",
		Sample: func(context.Context, string) (*pb.Metrics, error) { return nil, errors.New("TEST_ONLY_NO_SAMPLE") },
		Report: func(err error) { reported = append(reported, err) }}
	beat := func() []byte {
		t.Helper()
		if err := a.heartbeats(ctx, nil, nil, "", false, nil); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		content, err := os.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	for _, phase := range []string{"SWITCHED", "HEALTHY", "ROLLING_BACK"} {
		upgradeJournal(phase)
		if got := beat(); string(got) != "TEST_ONLY_INSTALLED_VERSION" {
			t.Fatal(phase, "replaced during an unfinished upgrade")
		}
	}
	upgradeJournal("DONE")
	if got := beat(); !bytes.HasPrefix(got, []byte("#!/bin/sh\n")) || !bytes.Contains(got, []byte("--uninstall")) {
		t.Fatal("not refreshed after the upgrade finished", reported)
	}
}
