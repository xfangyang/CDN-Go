package upgrade

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentupgrade"
	"cdn-go/pkg/licenseproto"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"google.golang.org/protobuf/types/known/timestamppb"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type testRuntime struct {
	versions []string
	reject   bool
}

func (r *testRuntime) Restart(ctx context.Context) error { return nil }
func (r *testRuntime) Ready(cfg config.Config, j Journal, v string) error {
	actual, e := binaryVersion(context.Background(), j.Binary)
	if e != nil {
		return e
	}
	r.versions = append(r.versions, actual)
	if r.reject && v == j.Payload.Version {
		return ErrServiceFailed
	}
	if actual != v {
		return fmt.Errorf("TEST ONLY health failed")
	}
	return nil
}

type testReporter struct {
	stages   []string
	rollback bool
	offline  bool
}

func (r *testReporter) UpgradeStatus(ctx context.Context, q *pb.UpgradeStatusRequest) (*pb.UpgradeStatusResponse, error) {
	r.stages = append(r.stages, q.Stage)
	action := "WAIT"
	switch q.Stage {
	case "HEALTHY":
		if r.offline {
			return nil, fmt.Errorf("TEST ONLY controller unavailable")
		}
		action = "COMPLETE"
		if r.rollback {
			action = "ROLLBACK"
		}
	case "FAILED":
		action = "ROLLBACK"
	case "ROLLED_BACK":
		action = "COMPLETE"
	}
	return &pb.UpgradeStatusResponse{Action: action, ExecutionDeadline: timestamppb.New(time.Now().Add(agentupgrade.HealthTimeout))}, nil
}

// R-NODE-07 / U-046: actual signed bytes are executed for --version; only confirmed health can finish an upgrade.
func TestM308InstallRollbackAndInterruptedSwitch(t *testing.T) {
	for _, mode := range []string{"success", "wrong-version", "bad-signature", "health-failed", "controller-rollback", "crash-switched", "offline-restart"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			cfg := config.Config{Root: root, MainIP: "192.0.2.8", MasterURL: "http://localhost:1", OpenRestyBinary: "/TEST-ONLY/openresty", ReleasePublicKeyFile: filepath.Join(root, "release.pem")}
			must(t, state.PrivateDirectory(directory(cfg)))
			must(t, state.PrivateDirectory(filepath.Join(root, "bin")))
			source := []byte("#!/bin/sh\necho 1.9.0\n")
			candidate := []byte("#!/bin/sh\necho 1.10.0\n")
			if mode == "wrong-version" {
				candidate = []byte("#!/bin/sh\necho 2.0.0\n")
			}
			binary := filepath.Join(root, "bin/cdn-agent")
			must(t, os.WriteFile(binary, source, 0700))
			h := sha256.Sum256(candidate)
			public, private, e := ed25519.GenerateKey(rand.Reader)
			must(t, e)
			der, e := x509.MarshalPKIXPublicKey(public)
			must(t, e)
			must(t, os.WriteFile(cfg.ReleasePublicKeyFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600))
			m := licenseproto.ReleaseManifest{Schema: "v1", Version: "1.10.0", MinimumUpgradeVersion: "1.9.0", Channel: "trial", PublishedAt: "2026-10-22T00:00:00Z", Files: []licenseproto.ReleaseFile{{Name: "TEST-ONLY-agent", SHA256: hex.EncodeToString(h[:]), Size: int64(len(candidate))}}}
			signed, e := licenseproto.SignRelease(m, private)
			must(t, e)
			canonical, e := m.Canonical()
			must(t, e)
			mh := sha256.Sum256(canonical)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Release-Manifest", base64.RawURLEncoding.EncodeToString(canonical))
				sig := signed.Signature
				if mode == "bad-signature" {
					sig = strings.Repeat("A", 86)
				}
				w.Header().Set("X-Release-Signature", sig)
				_, _ = w.Write(candidate)
			}))
			defer server.Close()
			cfg.MasterURL = server.URL
			p := agentupgrade.Payload{BatchID: 1, TargetID: 2, Source: "1.9.0", Version: "1.10.0", Minimum: "1.9.0", ManifestSHA256: hex.EncodeToString(mh[:]), Name: m.Files[0].Name, SHA256: m.Files[0].SHA256, Size: m.Files[0].Size}
			sh := sha256.Sum256(source)
			j := Journal{Schema: 1, Payload: p, NodeID: 7, TaskID: 3, Revision: 1, ConfigPath: filepath.Join(root, "config"), Binary: binary, SourceSHA256: hex.EncodeToString(sh[:]), Phase: "PREPARED"}
			must(t, copyBinary(binary, filepath.Join(jobDirectory(cfg, j), "previous"), j.SourceSHA256))
			if mode == "crash-switched" {
				must(t, os.WriteFile(binary, candidate, 0700))
				j.Phase = "SWITCHING"
			}
			if mode == "offline-restart" {
				must(t, os.WriteFile(binary, candidate, 0700))
				j.Phase = "HEALTHY"
				j.LastAck = time.Now().Add(-61 * time.Second)
				j.RestartedAt = time.Now().Add(-time.Minute)
			}
			must(t, save(cfg, j))
			reporter := &testReporter{rollback: mode == "controller-rollback", offline: mode == "offline-restart"}
			runtime := &testRuntime{reject: mode == "health-failed"}
			c := &client.Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: 7, Credential: []byte(strings.Repeat("T", 32)), Now: time.Now}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			must(t, (&Runner{Config: cfg, Client: c, Reporter: reporter, Runtime: runtime, Interval: 5 * time.Millisecond, Report: func(e error) { t.Log(e) }}).Run(ctx))
			v, e := binaryVersion(t.Context(), binary)
			must(t, e)
			want := "1.9.0"
			if mode == "success" {
				want = "1.10.0"
			}
			if v != want {
				t.Fatalf("actual process version %s, want %s", v, want)
			}
			stored, e := load(cfg)
			must(t, e)
			if stored.Phase != "DONE" {
				t.Fatal(stored.Phase)
			}
			if mode != "success" {
				if !strings.Contains(strings.Join(reporter.stages, ","), "ROLLED_BACK") {
					t.Fatal(reporter.stages)
				}
			}
			previous, e := os.ReadFile(filepath.Join(jobDirectory(cfg, j), "previous"))
			must(t, e)
			if string(previous) != string(source) {
				t.Fatal("stable binary changed")
			}
		})
	}
}
func TestM308JournalAndAtomicReplacementRejectEscapes(t *testing.T) {
	cfg := config.Config{Root: t.TempDir()}
	active, e := Active(cfg)
	must(t, e)
	if active {
		t.Fatal("unexpected upgrade")
	}
	must(t, state.PrivateDirectory(directory(cfg)))
	must(t, os.WriteFile(filepath.Join(directory(cfg), "active.json"), []byte(`{"schema":99}`), 0600))
	_, e = Active(cfg)
	if e == nil {
		t.Fatal("corrupt journal accepted")
	}
	source := filepath.Join(t.TempDir(), "source")
	must(t, os.WriteFile(source, []byte("TEST ONLY binary"), 0700))
	hash, e := fileDigest(source)
	must(t, e)
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	external := filepath.Join(t.TempDir(), "external")
	must(t, os.WriteFile(external, []byte("TEST ONLY untouched"), 0600))
	must(t, os.Symlink(external, dest))
	if copyBinary(source, dest, hash) == nil {
		t.Fatal("symlink accepted")
	}
	var value Journal
	raw, _ := json.Marshal(value)
	if len(raw) == 0 {
		t.Fatal("journal encoding failed")
	}
}

type refusingReporter struct{ reason string }

func (r refusingReporter) UpgradeStatus(context.Context, *pb.UpgradeStatusRequest) (*pb.UpgradeStatusResponse, error) {
	return nil, client.HTTPFailure(http.StatusConflict, []byte(`{"reason":"`+r.reason+`"}`))
}

// R-NODE-07: an attempt the master no longer accepts is dropped before anything is
// replaced, so it cannot block the next upgrade. A passing refusal is kept for retry.
func TestM308RefusedAttemptDoesNotBlockLaterUpgrades(t *testing.T) {
	for reason, dropped := range map[string]bool{
		"NODE_UPGRADE_LEASE_LOST": true, "NODE_UPGRADE_VERSION_CHANGED": true, "NODE_UPGRADE_OFFLINE": false,
	} {
		t.Run(reason, func(t *testing.T) {
			root := t.TempDir()
			cfg := config.Config{Root: root, MainIP: "192.0.2.8", MasterURL: "http://localhost:1", OpenRestyBinary: "/TEST-ONLY/openresty"}
			must(t, state.PrivateDirectory(directory(cfg)))
			digest := strings.Repeat("a", 64)
			p := agentupgrade.Payload{BatchID: 1, TargetID: 2, Source: "1.9.0", Version: "1.10.0", Minimum: "1.9.0", ManifestSHA256: digest, Name: "TEST-ONLY-agent", SHA256: digest, Size: 1}
			must(t, save(cfg, Journal{Schema: 1, Payload: p, NodeID: 7, TaskID: 3, Revision: 1, ConfigPath: filepath.Join(root, "config"), Binary: filepath.Join(root, "bin/cdn-agent"), SourceSHA256: digest, Phase: "PREPARED"}))
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			c := &client.Client{NodeID: 7, Credential: []byte(strings.Repeat("T", 32)), Now: time.Now}
			e := (&Runner{Config: cfg, Client: c, Reporter: refusingReporter{reason}, Runtime: &testRuntime{}, Interval: time.Millisecond, Report: func(e error) { t.Log(e) }}).Run(ctx)
			stored, loadErr := load(cfg)
			must(t, loadErr)
			if dropped && (e != nil || stored.Phase != "DONE") {
				t.Fatal(e, stored.Phase)
			}
			if !dropped && (e == nil || stored.Phase != "PREPARED") {
				t.Fatal(e, stored.Phase)
			}
		})
	}
}
