// Package testnodeartifacts builds inert, isolated U-039 test fixtures. Never ship these as installable artifacts.
package testnodeartifacts

import (
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
)

const Version = "0.0.0-test-only-m301"

type Fixture struct {
	ConfigFile, KeyFile, Directory string
	Public                         ed25519.PublicKey
	Private                        ed25519.PrivateKey
	Manifest                       licenseproto.ReleaseManifest
}

func Create(root string) (Fixture, error) {
	f := Fixture{ConfigFile: filepath.Join(root, "catalog.json"), KeyFile: filepath.Join(root, "test-only-release-public.pem"), Directory: filepath.Join(root, Version)}
	if err := os.MkdirAll(f.Directory, 0700); err != nil {
		return f, err
	}
	var err error
	f.Public, f.Private, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return f, err
	}
	public, err := x509.MarshalPKIXPublicKey(f.Public)
	if err != nil {
		return f, err
	}
	if err = os.WriteFile(f.KeyFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}), 0600); err != nil {
		return f, err
	}
	f.Manifest = licenseproto.ReleaseManifest{Schema: "v1", Version: Version, Channel: "trial", PublishedAt: "2026-10-21T00:00:00Z", MinimumUpgradeVersion: "0.0.0", Files: []licenseproto.ReleaseFile{}}
	names := []string{"test-only-agent.txt", "test-only-openresty.txt", "test-only-filebeat.txt"}
	for _, name := range names {
		raw := []byte("TEST ONLY inert artifact; never execute or install: " + name + "\n")
		sum := sha256.Sum256(raw)
		if err = os.WriteFile(filepath.Join(f.Directory, name), raw, 0600); err != nil {
			return f, err
		}
		f.Manifest.Files = append(f.Manifest.Files, licenseproto.ReleaseFile{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))})
	}
	cfg := nodeartifacts.Config{Releases: []nodeartifacts.Entry{{Version: Version, Components: nodeartifacts.Components{Agent: names[0], OpenResty: names[1], Filebeat: names[2]}}}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return f, err
	}
	if err = os.WriteFile(f.ConfigFile, raw, 0600); err != nil {
		return f, err
	}
	return f, f.SaveManifest()
}
func (f Fixture) SaveManifest() error {
	signed, err := licenseproto.SignRelease(f.Manifest, f.Private)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.Directory, "manifest.json"), raw, 0600)
}

// AddUpgrade appends one inert signed SemVer release for M3-08 browser admission tests. / 不提供可安装程序。
func (f Fixture) AddUpgrade() error {
	root := filepath.Dir(f.Directory)
	dir := filepath.Join(root, "1.10.0")
	if e := os.Mkdir(dir, 0700); e != nil {
		return e
	}
	m := f.Manifest
	m.Version = "1.10.0"
	m.MinimumUpgradeVersion = "1.9.0"
	for _, file := range m.Files {
		raw, e := os.ReadFile(filepath.Join(f.Directory, file.Name))
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(dir, file.Name), raw, 0600); e != nil {
			return e
		}
	}
	signed, e := licenseproto.SignRelease(m, f.Private)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(signed)
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600); e != nil {
		return e
	}
	raw, e = os.ReadFile(f.ConfigFile)
	if e != nil {
		return e
	}
	var cfg nodeartifacts.Config
	if e = json.Unmarshal(raw, &cfg); e != nil {
		return e
	}
	entry := cfg.Releases[0]
	entry.Version = m.Version
	cfg.Releases = append(cfg.Releases, entry)
	raw, e = json.Marshal(cfg)
	if e != nil {
		return e
	}
	return os.WriteFile(f.ConfigFile, raw, 0600)
}
