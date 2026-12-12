//go:build integration

package apply

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
)

type rotationRenderer struct {
	base render.Renderer
	logs string
}

func (r rotationRenderer) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (render.Plan, error) {
	p, e := r.base.Render(dir, b, m)
	if e != nil {
		return p, e
	}
	e = state.AtomicWrite(filepath.Join(dir, "conf/sites/rotation.conf"), []byte("server { listen 127.0.0.1:18090; server_name test.invalid; access_log '"+r.logs+"/access.json' cdn_0; location / { return 200 'TEST_ONLY_M310'; } }"))
	return p, e
}

// M3-10/U-049: verified master receives USR1; writes move to the new file and
// the old inode remains retained and owned. This runs pinned real OpenResty.
func TestM310RealLogRotation(t *testing.T) {
	if launchLinux(t, "TestM310RealLogRotation") {
		return
	}
	root := "/fixture"
	must(t, os.Chmod(root, 0711))
	journal := filepath.Join(root, "ownership.json")
	must(t, os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_INSTALLATION","files":{},"directories":{}}`), 0600))
	t.Setenv(ownership.Environment, journal)
	e, s, _ := newEngineAt(t, "/fixture/final")
	logs := "/fixture/logs"
	s.nginx = map[string]json.RawMessage{"log_dir": json.RawMessage(`"/fixture/logs"`), "cache_dir": json.RawMessage(`"/fixture/cache"`)}
	e.Renderer = rotationRenderer{base: render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}, logs: logs}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
	must(t, e.Apply(t.Context(), 1))
	defer func() { must(t, run.Stop(t.Context())) }()
	request := func(path string) {
		resp, err := http.Get("http://127.0.0.1:18090/" + path)
		must(t, err)
		_, err = io.Copy(io.Discard, resp.Body)
		must(t, err)
		must(t, resp.Body.Close())
		if resp.StatusCode != 200 {
			t.Fatal("controlled log request failed")
		}
	}
	wait := func(path, value string) {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			raw, err := os.ReadFile(path)
			if err == nil && strings.Contains(string(raw), value) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("real OpenResty did not write expected log: stage=%s", value)
	}
	path := filepath.Join(logs, "access.json")
	request("before-rotation")
	wait(path, "before-rotation")
	old := path + "-20261024-1"
	must(t, os.Rename(path, old))
	must(t, os.WriteFile(path, nil, 0600))
	must(t, ownership.Rotated(path))
	must(t, run.Reopen(t.Context()))
	master, err := run.master()
	must(t, err)
	if master == nil {
		t.Fatal("verified master missing")
	}
	defer master.Release()
	for deadline := time.Now().Add(3 * time.Second); ; {
		pids, err := children(master.Pid)
		must(t, err)
		pids[fmt.Sprint(master.Pid)] = true
		pending := false
		for pid := range pids {
			fds, err := os.ReadDir("/proc/" + pid + "/fd")
			must(t, err)
			for _, fd := range fds {
				link, err := os.Readlink("/proc/" + pid + "/fd/" + fd.Name())
				if err == nil && link == old {
					pending = true
				}
			}
		}
		if !pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("USR1 reopen did not settle")
		}
		time.Sleep(20 * time.Millisecond)
	}
	request("after-rotation")
	wait(path, "after-rotation")
	raw, err := os.ReadFile(old)
	must(t, err)
	if strings.Contains(string(raw), "after-rotation") {
		t.Fatal("old log still used after USR1")
	}
	raw, err = os.ReadFile(journal)
	must(t, err)
	var value struct {
		Files map[string]ownership.Entry `json:"files"`
	}
	must(t, json.Unmarshal(raw, &value))
	if value.Files[path].Inode == value.Files[old].Inode || value.Files[old].Inode == 0 {
		t.Fatal("rotated ownership lost")
	}
	must(t, os.WriteFile("/fixture/SUCCESS", []byte("real OpenResty USR1 daily rotation and retained inode ownership passed\n"), 0600))
}

// M3-10: reuse the final identity, signed bundle, log history and inode records.
func TestM310RetainedLogRotation(t *testing.T) {
	if os.Getenv("CDN_M304_LINUX") != "1" && os.Getenv("CDN_M310_REVIEW_DIR") == "" {
		// No retained review dataset: produce one here first, so the reuse
		// path is exercised in CI too and not only on a reviewer's machine.
		t.Setenv("CDN_M310_REVIEW_DIR", t.TempDir())
		launchLinux(t, "TestM310RealLogRotation")
	}
	if launchLinux(t, "TestM310RetainedLogRotation") {
		return
	}
	if _, e := os.Stat("/fixture/SUCCESS"); e != nil {
		t.Fatal("final passed dataset required")
	}
	t.Setenv(ownership.Environment, "/fixture/ownership.json")
	e, _, _ := newEngineAt(t, "/fixture/final")
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
	defer func() { must(t, run.Stop(t.Context())) }()
	_, plan, err := e.load(e.Current())
	must(t, err)
	must(t, probe.Check(t.Context(), plan))
	before, err := os.ReadFile("/fixture/logs/access.json-20261024-1")
	must(t, err)
	resp, err := http.Get("http://127.0.0.1:18090/retained-reuse")
	must(t, err)
	must(t, resp.Body.Close())
	if resp.StatusCode != 200 {
		t.Fatal("retained configuration not serving")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		raw, err := os.ReadFile("/fixture/logs/access.json")
		must(t, err)
		if strings.Contains(string(raw), "retained-reuse") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("retained log not writable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	after, err := os.ReadFile("/fixture/logs/access.json-20261024-1")
	must(t, err)
	if string(before) != string(after) {
		t.Fatal("historical rotation file changed")
	}
	raw, err := os.ReadFile("/fixture/logs/error.log")
	must(t, err)
	if strings.Contains(string(raw), "chmod()") {
		t.Fatal("Unix socket capability failed on native fixture filesystem")
	}
	t.Log("M3-10 original identity/bundle/history reused")
}
