package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cdn-go/pkg/nodeartifacts"
)

// S8/S9: a release added by the tool must verify with the catalogue's trust root,
// and the same version cannot be added twice.
func TestS8ReleaseToolAddsVerifiableRelease(t *testing.T) {
	root := t.TempDir()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "release.pem")
	if err = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, "0.8.0")
	if err = os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"agent": "old agent", "openresty.tar.gz": "runtime", "filebeat.tar.gz": "beat"} {
		if err = os.WriteFile(filepath.Join(old, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := json.Marshal(nodeartifacts.Config{Releases: []nodeartifacts.Entry{{Version: "0.8.0", Components: nodeartifacts.Components{Agent: "agent", OpenResty: "openresty.tar.gz", Filebeat: "filebeat.tar.gz"}}}})
	if err = os.WriteFile(filepath.Join(root, "catalog.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	newAgent := filepath.Join(t.TempDir(), "new-agent")
	if err = os.WriteFile(newAgent, []byte("new agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = run(root, "0.8.0", "0.8.1", newAgent, keyFile, time.Now()); err != nil {
		t.Fatal(err)
	}
	catalog, err := nodeartifacts.Load(filepath.Join(root, "catalog.json"), public)
	if err != nil {
		t.Fatal(err)
	}
	release, err := catalog.Get("0.8.1")
	if err != nil || len(release.Files) != 3 || release.MinimumUpgradeVersion != "0.0.0" {
		t.Fatalf("release %+v %v", release, err)
	}
	if err = run(root, "0.8.0", "0.8.1", newAgent, keyFile, time.Now()); err == nil {
		t.Fatal("duplicate version accepted")
	}
}
