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

	"cdn-go/pkg/licenseproto"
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
	if err = run(root, "0.8.0", "0.8.1", newAgent, "", keyFile, time.Now()); err != nil {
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
	if err = run(root, "0.8.0", "0.8.1", newAgent, "", keyFile, time.Now()); err == nil {
		t.Fatal("duplicate version accepted")
	}
	// A new runtime package replaces the reused one.
	runtime := filepath.Join(t.TempDir(), "openresty-2.tar.gz")
	if err = os.WriteFile(runtime, []byte("new runtime"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = run(root, "0.8.1", "0.8.2", newAgent, runtime, keyFile, time.Now()); err != nil {
		t.Fatal(err)
	}
	if catalog, err = nodeartifacts.Load(filepath.Join(root, "catalog.json"), public); err != nil {
		t.Fatal(err)
	}
	release, err = catalog.Get("0.8.2")
	if err != nil || release.Files[1].Component != "openresty" || release.Files[1].Name != "openresty-2.tar.gz" || release.Files[1].Size != 11 {
		t.Fatalf("release %+v %v", release, err)
	}
}

// S8: after a key replacement the catalogue verifies only with the new key and
// keeps the same manifest digest; a monitor release verifies with that key.
func TestS8ReleaseToolReplacesKeyAndPublishesMonitor(t *testing.T) {
	root := t.TempDir()
	oldPublic, oldPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(root, "0.8.0")
	if err = os.Mkdir(release, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: "0.8.0", Channel: "stable", PublishedAt: "2026-12-23T00:00:00Z", MinimumUpgradeVersion: "0.0.0"}
	for _, name := range []string{"agent", "openresty.tar.gz", "filebeat.tar.gz"} {
		if err = os.WriteFile(filepath.Join(release, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		sum, size, e := digest(filepath.Join(release, name))
		if e != nil {
			t.Fatal(e)
		}
		manifest.Files = append(manifest.Files, licenseproto.ReleaseFile{Name: name, SHA256: sum, Size: size})
	}
	raw, err := signed(manifest, oldPrivate)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(release, "manifest.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	config, _ := json.Marshal(nodeartifacts.Config{Releases: []nodeartifacts.Entry{{Version: "0.8.0", Components: nodeartifacts.Components{Agent: "agent", OpenResty: "openresty.tar.gz", Filebeat: "filebeat.tar.gz"}}}})
	if err = os.WriteFile(filepath.Join(root, "catalog.json"), config, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "release-public.pem"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	digestOf := func(key ed25519.PublicKey) (string, error) {
		catalog, e := nodeartifacts.Load(filepath.Join(root, "catalog.json"), key)
		if e != nil {
			return "", e
		}
		r, e := catalog.Get("0.8.0")
		return r.ManifestSHA256, e
	}
	before, err := digestOf(oldPublic)
	if err != nil {
		t.Fatal(err)
	}

	keyFile := filepath.Join(t.TempDir(), "release.pem")
	if err = rekey(root, keyFile); err != nil {
		t.Fatal(err)
	}
	newPublic, err := nodeartifacts.LoadPublicKey(filepath.Join(root, "release-public.pem"))
	if err != nil {
		t.Fatal(err)
	}
	after, err := digestOf(newPublic)
	if err != nil || after != before {
		t.Fatalf("digest %q want %q: %v", after, before, err)
	}
	if _, err = digestOf(oldPublic); err == nil {
		t.Fatal("old key still verifies")
	}
	if err = rekey(root, keyFile); err == nil {
		t.Fatal("an existing key file must not be overwritten")
	}

	monitorRoot, binary := filepath.Join(t.TempDir(), "monitor"), filepath.Join(t.TempDir(), "cdn-monitor")
	if err = os.WriteFile(binary, []byte("monitor"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = publishMonitor(monitorRoot, "0.8.0", binary, keyFile, time.Now()); err != nil {
		t.Fatal(err)
	}
	if raw, err = os.ReadFile(filepath.Join(monitorRoot, "0.8.0", "manifest.json")); err != nil {
		t.Fatal(err)
	}
	release2, err := licenseproto.DecodeSignedRelease(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got, e := licenseproto.VerifyRelease(release2, newPublic); e != nil || got.Files[0].Name != "cdn-monitor-linux-amd64" {
		t.Fatalf("monitor manifest %+v %v", got, e)
	}
	if err = publishMonitor(monitorRoot, "0.8.0", binary, keyFile, time.Now()); err == nil {
		t.Fatal("the same monitor version cannot be published twice")
	}
}
