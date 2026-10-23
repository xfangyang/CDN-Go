package apply

import (
	"bytes"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/nginxsetting"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"google.golang.org/protobuf/proto"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testSource struct {
	key           ed25519.PrivateKey
	posts         []*pb.ConfigResultRequest
	postError     error
	downloadError error
	nginx         map[string]json.RawMessage
	pages         map[string]string
	alter         func([]byte, *configbundle.Metadata)
}

func (s *testSource) Config(_ context.Context, v uint64, _ ed25519.PublicKey) ([]byte, configbundle.Metadata, error) {
	if s.downloadError != nil {
		return nil, configbundle.Metadata{}, s.downloadError
	}
	b := configbundle.Empty(configbundle.Node{ID: "1", Type: "L1", AreaID: "1", Name: "TEST ONLY M304", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	b.Nginx = map[string]json.RawMessage{"worker_processes": json.RawMessage(`1`)}
	for key, value := range s.nginx {
		b.Nginx[key] = value
	}
	for key, value := range s.pages {
		b.ErrorPages[key] = value
	}
	wire, err := configbundle.Encode(b)
	if err != nil {
		return nil, configbundle.Metadata{}, err
	}
	m := configbundle.Metadata{NodeID: 1, Version: v, Schema: 1, SHA256: configbundle.SHA256(wire), Size: int64(len(wire))}
	m.Signature, err = configbundle.Sign(s.key, m)
	if s.alter != nil {
		s.alter(wire, &m)
	}
	return wire, m, err
}
func (s *testSource) ConfigResult(_ context.Context, r *pb.ConfigResultRequest) error {
	if s.postError != nil {
		return s.postError
	}
	s.posts = append(s.posts, proto.Clone(r).(*pb.ConfigResultRequest))
	return nil
}

type testRuntime struct {
	testError, reloadError error
	reloads                int
	stops                  int
}

func (r *testRuntime) Test(context.Context, string, nginxsetting.Settings) error { return r.testError }
func (r *testRuntime) Reload(context.Context) error {
	r.reloads++
	err := r.reloadError
	r.reloadError = nil
	return err
}
func (r *testRuntime) Stop(context.Context) error { r.stops++; return nil }
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func newEngine(t *testing.T) (*Engine, *testSource, *testRuntime) {
	t.Helper()
	e, s, r := newEngineAt(t, t.TempDir())
	must(t, e.Recover(t.Context()))
	return e, s, r
}
func newEngineAt(t *testing.T, work string) (*Engine, *testSource, *testRuntime) {
	t.Helper()
	store, err := state.Open(filepath.Join(work, "agent"))
	must(t, err)
	t.Cleanup(func() { must(t, store.Close()) })
	token := strings.Repeat("A", 43)
	if existing, err := store.Load(); err == nil && existing != nil {
		token = ""
	}
	i, _, err := store.Prepare(&pb.RegisterRequest{InstallToken: token, MainIp: "192.0.2.40", Hostname: "TEST ONLY M304", Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", SupportedSchemaVersions: []uint32{1}}, false)
	must(t, err)
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x54}, 32)) // Obviously fake, local test-only key.
	public := key.Public().(ed25519.PublicKey)
	if i.NodeID == 0 {
		must(t, store.Registered(i, &pb.RegisterResponse{NodeId: 1, HeartbeatIntervalSeconds: 15, ConfigSigningPublicKey: public}))
	}
	source := &testSource{key: key}
	run := &testRuntime{}
	e := &Engine{Store: store, Source: source, NodeID: 1, Public: public, EdgeRoot: filepath.Join(work, "edge"), Runtime: run, Probe: func(context.Context, render.Plan) error { return nil }}
	e.Renderer = render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: filepath.Join(work, "openresty")}
	return e, source, run
}

// R-AGENT-04 / M3-04: real signed bytes and rendered files, durable exact result retry.
func TestM304DurableSuccessAndLostResult(t *testing.T) {
	e, s, r := newEngine(t)
	s.postError = errors.New("TEST ONLY master offline")
	if e.Apply(t.Context(), 1) == nil {
		t.Fatal("missing result delivery error")
	}
	if e.Current() != 1 || e.journal.Pending == nil || e.journal.Pending.Status != "APPLIED" {
		t.Fatal("verified application was not durable")
	}
	i, err := e.Store.Load()
	must(t, err)
	if i.AppliedVersion != 1 {
		t.Fatal("heartbeat identity did not follow verified version")
	}
	for _, name := range []string{"bundle.gz", "metadata.json", "plan.json", "runtime/policy/config.json", "runtime/conf/nginx.conf"} {
		info, err := os.Stat(filepath.Join(e.directory(1), name))
		must(t, err)
		if info.Mode().Perm() != 0600 {
			t.Fatal("private configuration mode differs", name)
		}
	}
	raw, err := os.ReadFile(filepath.Join(e.Store.Root, "state/config-apply"))
	must(t, err)
	if !strings.HasPrefix(string(raw), "enc:v1:") || bytes.Contains(raw, []byte("APPLIED")) {
		t.Fatal("pending configuration result was not encrypted")
	}
	s.postError = nil
	must(t, e.Flush(t.Context()))
	must(t, e.Apply(t.Context(), 1))
	must(t, e.Apply(t.Context(), 0))
	if r.reloads != 1 || len(s.posts) != 1 || s.posts[0].Version != 1 {
		t.Fatal("duplicate notification reapplied or changed terminal result")
	}
	target, err := os.Readlink(filepath.Join(e.EdgeRoot, "current"))
	must(t, err)
	if target != e.runtimeDirectory(1) {
		t.Fatal("active directory is not the tested immutable directory")
	}
}

// R-AGENT-04: each failure stage keeps v1 and reports the confirmed rollback version.
func TestM304FailuresPreserveLastGood(t *testing.T) {
	for _, failure := range []string{"download", "sha", "signature", "metadata", "syntax", "reload", "probe"} {
		t.Run(failure, func(t *testing.T) {
			e, s, r := newEngine(t)
			must(t, e.Apply(t.Context(), 1))
			switch failure {
			case "download":
				s.downloadError = errors.New("TEST ONLY disconnected")
			case "sha":
				s.alter = func(w []byte, _ *configbundle.Metadata) { w[len(w)-1] ^= 1 }
			case "signature":
				s.alter = func(_ []byte, m *configbundle.Metadata) { m.Signature = strings.Repeat("A", 86) }
			case "metadata":
				s.alter = func(_ []byte, m *configbundle.Metadata) { m.Version = 3; m.Signature, _ = configbundle.Sign(s.key, *m) }
			case "syntax":
				r.testError = errors.New("TEST ONLY syntax")
			case "reload":
				r.reloadError = errors.New("TEST ONLY HUP")
			case "probe":
				e.Probe = func(_ context.Context, p render.Plan) error {
					if p.Version == 2 {
						return errors.New("TEST ONLY partial port failure")
					}
					return nil
				}
			}
			if e.Apply(t.Context(), 2) == nil {
				t.Fatal("failure was accepted")
			}
			must(t, e.Flush(t.Context()))
			if e.Current() != 1 || len(s.posts) != 2 || s.posts[1].Status != "FAILED" || s.posts[1].RollbackVersion != 1 {
				t.Fatal("last good version/result differs")
			}
			target, err := os.Readlink(filepath.Join(e.EdgeRoot, "current"))
			must(t, err)
			if target != e.runtimeDirectory(1) {
				t.Fatal("failed generation remained active")
			}
		})
	}
}

func stage(t *testing.T, e *Engine, s *testSource, v uint64) {
	t.Helper()
	wire, m, err := s.Config(t.Context(), v, e.Public)
	must(t, err)
	must(t, state.PrivateDirectory(e.directory(v)))
	must(t, state.AtomicWrite(filepath.Join(e.directory(v), "bundle.gz"), wire))
	raw, err := json.Marshal(m)
	must(t, err)
	must(t, state.AtomicWrite(filepath.Join(e.directory(v), "metadata.json"), raw))
	b, err := configbundle.Decode(wire)
	must(t, err)
	p, err := e.Renderer.Render(e.runtimeDirectory(v), b, m)
	must(t, err)
	raw, err = json.Marshal(p)
	must(t, err)
	must(t, state.AtomicWrite(filepath.Join(e.directory(v), "plan.json"), raw))
}

// R-AGENT-04: crash cut points before/after the atomic pointer, without network recovery.
func TestM304InterruptedSwitchRecovery(t *testing.T) {
	for _, phase := range []string{"DOWNLOADING", "STAGED", "SWITCHED", "ROLLING_BACK"} {
		t.Run(phase, func(t *testing.T) {
			e, s, _ := newEngine(t)
			must(t, e.Apply(t.Context(), 1))
			stage(t, e, s, 2)
			j := e.journal
			j.Flight = 2
			j.Phase = phase
			must(t, e.save(j))
			if phase == "SWITCHED" || phase == "ROLLING_BACK" {
				must(t, e.activate(2))
			}
			restarted := &Engine{Store: e.Store, Source: s, NodeID: e.NodeID, Public: e.Public, EdgeRoot: e.EdgeRoot, Renderer: e.Renderer, Runtime: e.Runtime, Probe: e.Probe}
			must(t, restarted.Recover(t.Context()))
			if restarted.Current() != 1 || restarted.journal.Pending == nil || restarted.journal.Pending.ErrorCode != "CONFIG_INTERRUPTED" || restarted.journal.Pending.RollbackVersion != 1 {
				t.Fatal("interrupted switch lost recovery/result")
			}
			must(t, restarted.Flush(t.Context()))
		})
	}
}

// U-041: latest five plus an older active/rollback generation, then shrink after unpinning.
func TestM304RetentionPinsAndSafeDeletion(t *testing.T) {
	e, _, r := newEngine(t)
	must(t, e.Apply(t.Context(), 1))
	r.testError = errors.New("TEST ONLY syntax failure")
	for v := uint64(2); v <= 9; v++ {
		if e.Apply(t.Context(), v) == nil {
			t.Fatal("invalid syntax accepted")
		}
		must(t, e.Flush(t.Context()))
	}
	entries, err := os.ReadDir(filepath.Join(e.Store.Root, "bundles"))
	must(t, err)
	if len(entries) != 6 {
		t.Fatal("five history entries displaced a pinned version", len(entries))
	}
	r.testError = nil
	must(t, e.Apply(t.Context(), 10))
	if _, err = os.Stat(e.directory(1)); err != nil {
		t.Fatal("rollback version was deleted")
	}
	must(t, e.Apply(t.Context(), 11))
	if _, err = os.Stat(e.directory(1)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("released old rollback did not converge")
	}
	outside := filepath.Join(t.TempDir(), "do-not-delete")
	must(t, os.WriteFile(outside, []byte("TEST ONLY"), 0600))
	must(t, os.Symlink(filepath.Dir(outside), e.directory(999)))
	if e.GC() == nil {
		t.Fatal("GC followed unsafe version entry")
	}
	if _, err = os.Stat(outside); err != nil {
		t.Fatal("GC damaged data outside owned versions")
	}
}

// M3-04 regression: nginx -t's empty PID is not a running master; malformed nonempty PIDs stay rejected.
func TestM304EmptySyntaxTestPIDAndOwnershipGuards(t *testing.T) {
	root := t.TempDir()
	must(t, os.Mkdir(filepath.Join(root, "run"), 0700))
	r := OpenResty{EdgeRoot: root}
	path := filepath.Join(root, "run/nginx.pid")
	for _, raw := range []string{"", "\n", "invalid", "0", "1"} {
		must(t, os.WriteFile(path, []byte(raw), 0600))
		p, err := r.master()
		if raw == "" || raw == "\n" {
			if err != nil || p != nil {
				t.Fatal("syntax-test empty PID was treated as a master", err)
			}
		} else if err == nil {
			t.Fatal("unsafe PID was accepted", raw)
		}
	}
	must(t, os.Remove(path))
	must(t, os.Symlink(filepath.Join(root, "outside"), path))
	if _, err := r.master(); err == nil {
		t.Fatal("PID symlink was accepted")
	}
	if !mappedExecutable([]byte("001-002 r-xp 0000 00:01 123 /trusted/nginx\n"), "/trusted/nginx") || mappedExecutable([]byte("001-002 r--p 0000 00:01 123 /trusted/nginx\n"), "/trusted/nginx") || mappedExecutable([]byte("001-002 r-xp 0000 00:01 123 /other/nginx\n"), "/trusted/nginx") {
		t.Fatal("process executable identity weakened")
	}
	if parentPID([]byte("Name:\tnginx\nPPid:\t1\n")) != 1 || parentPID(nil) != 0 {
		t.Fatal("parent process identity differs")
	}
}

// U-043: native nginx may silently recreate resized zones. Agent must preserve uncollected minutes.
func TestM305LiveZoneResizeRejectedBeforeReload(t *testing.T) {
	for _, name := range []string{"cdn_policy", "cdn_metering", "cdn_conn"} {
		t.Run(name, func(t *testing.T) {
			e, s, r := newEngine(t)
			must(t, e.Apply(t.Context(), 1))
			before := r.reloads
			s.nginx = map[string]json.RawMessage{"lua_shared_dicts": json.RawMessage(`{"` + name + `":1048576}`)}
			err := e.Apply(t.Context(), 2)
			var failure *Failure
			if !errors.As(err, &failure) || failure.Code != "CONFIG_SHARED_MEMORY_RESIZE_REQUIRES_RESTART" || e.Current() != 1 || r.reloads != before {
				t.Fatal("live zone state was exposed to resize", err, e.Current(), r.reloads)
			}
		})
	}
}
