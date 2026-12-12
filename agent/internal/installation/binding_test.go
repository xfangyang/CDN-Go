package installation

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/licenseproto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// U-050 / M3-10: success advances Agent alone, rollback restores its proof,
// tampered proofs and mismatched local programs cannot change confirmed state.
func TestM310ConfirmedMixedComponentsAndRollback(t *testing.T) {
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	root := filepath.Join(t.TempDir(), "agent")
	must(state.PrivateDirectory(root))
	must(state.PrivateDirectory(filepath.Join(root, "install")))
	public, private, e := ed25519.GenerateKey(rand.Reader)
	must(e)
	der, e := x509.MarshalPKIXPublicKey(public)
	must(e)
	key := filepath.Join(root, "public.pem")
	must(os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600))
	makeRows := func(version string, content []byte) []*pb.InstallationComponent {
		sum := sha256.Sum256(content)
		manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: version, Channel: "stable", PublishedAt: "2026-10-24T00:00:00Z", MinimumUpgradeVersion: "0.0.0", Files: []licenseproto.ReleaseFile{{Name: "test-agent", Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}}}
		signed, e := licenseproto.SignRelease(manifest, private)
		must(e)
		digest := sha256.Sum256(signed.Manifest)
		rows := []*pb.InstallationComponent{}
		for _, component := range []string{"agent", "openresty", "filebeat"} {
			rows = append(rows, &pb.InstallationComponent{Component: component, Version: version, ManifestSha256: hex.EncodeToString(digest[:]), Name: "test-agent", Sha256: hex.EncodeToString(sum[:]), Size: uint64(len(content)), Manifest: signed.Manifest, Signature: signed.Signature})
		}
		return rows
	}
	before := makeRows("1.0.0", []byte("TEST_ONLY_V1"))
	after := makeRows("2.0.0", []byte("TEST_ONLY_V2"))
	after[1] = proto.Clone(before[1]).(*pb.InstallationComponent)
	after[2] = proto.Clone(before[2]).(*pb.InstallationComponent)
	must(Verify(after, key))
	bad := proto.Clone(after[0]).(*pb.InstallationComponent)
	bad.Signature = base64.RawURLEncoding.EncodeToString(make([]byte, 64))
	if Verify([]*pb.InstallationComponent{bad, after[1], after[2]}, key) == nil {
		t.Fatal("bad signature accepted")
	}
	raw, e := json.Marshal(before)
	must(e)
	must(state.AtomicWrite(filepath.Join(root, "install/components.json"), raw))
	journal := filepath.Join(root, "install/ownership.json")
	must(os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_INSTALLATION","files":{},"directories":{}}`), 0600))
	t.Setenv(ownership.Environment, journal)
	must(state.PrivateDirectory(filepath.Join(root, "bin")))
	binary := filepath.Join(root, "bin/cdn-agent")
	must(state.AtomicWrite(binary, []byte("TEST_ONLY_V2")))
	rows := after
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/agent/v1/installation" || r.Header.Get("X-Node-Id") != "7" {
			t.Error("repair metadata identity missing")
		}
		raw, e := protojson.Marshal(&pb.InstallationResponse{Components: rows, UpgradePending: true})
		if e != nil {
			t.Error(e)
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	c := &client.Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: 7, Credential: bytes.Repeat([]byte("T"), 32), Now: time.Now}
	cfg := config.Config{Root: root, ReleasePublicKeyFile: key}
	must(Confirm(t.Context(), c, cfg, "2.0.0"))
	raw, e = os.ReadFile(filepath.Join(root, "install/components.json"))
	must(e)
	var saved []*pb.InstallationComponent
	must(json.Unmarshal(raw, &saved))
	if saved[0].Version != "2.0.0" || saved[1].Version != "1.0.0" {
		t.Fatal("mixed binding was not preserved")
	}
	must(state.AtomicWrite(binary, []byte("TEST_ONLY_BAD")))
	if Confirm(t.Context(), c, cfg, "2.0.0") == nil {
		t.Fatal("mismatched binary accepted")
	}
	rows = before
	must(state.AtomicWrite(binary, []byte("TEST_ONLY_V1")))
	must(Confirm(t.Context(), c, cfg, "1.0.0"))
	raw, e = os.ReadFile(filepath.Join(root, "install/components.json"))
	must(e)
	must(json.Unmarshal(raw, &saved))
	if saved[0].Version != "1.0.0" {
		t.Fatal("rollback binding not restored")
	}
}
