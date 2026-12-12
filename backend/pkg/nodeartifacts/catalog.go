// Package nodeartifacts verifies the immutable local node release catalogue. / U-039 节点制品目录。
package nodeartifacts

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"cdn-go/pkg/licenseproto"
)

var ErrUnavailable = errors.New("NODE_ARTIFACTS_UNAVAILABLE")

// Components comes only from trusted deployment configuration, never portal input.
type Components struct {
	Agent     string `json:"agent"`
	OpenResty string `json:"openresty"`
	Filebeat  string `json:"filebeat"`
}
type Entry struct {
	Version    string     `json:"version"`
	Components Components `json:"components"`
}
type Config struct {
	Releases []Entry `json:"releases"`
}
type Artifact struct {
	Component string `json:"component"`
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
}
type Release struct {
	Version               string
	MinimumUpgradeVersion string
	Channel               string
	ManifestSHA256        string
	Files                 []Artifact
}
type Catalog struct {
	root    string
	key     ed25519.PublicKey
	entries []Entry
	mu      sync.Mutex
	seen    map[string]string
}

// LoadPublicKey accepts only a preprovisioned PKIX Ed25519 public key. / 公钥不取自清单或请求。
func LoadPublicKey(path string) (ed25519.PublicKey, error) {
	raw, err := readRegular(path, 16384)
	if err != nil {
		return nil, ErrUnavailable
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) != 0 || len(block.Headers) != 0 {
		return nil, ErrUnavailable
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, ErrUnavailable
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, ErrUnavailable
	}
	return key, nil
}
func Load(path string, key ed25519.PublicKey) (*Catalog, error) {
	if len(key) != ed25519.PublicKeySize {
		return nil, ErrUnavailable
	}
	raw, err := readRegular(path, licenseproto.MaxDocumentBytes)
	if err != nil {
		return nil, ErrUnavailable
	}
	var cfg Config
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF || cfg.Releases == nil || len(cfg.Releases) > 128 {
		return nil, ErrUnavailable
	}
	seen := map[string]bool{}
	for _, entry := range cfg.Releases {
		if !licenseproto.ValidReleaseName(entry.Version) || seen[entry.Version] {
			return nil, ErrUnavailable
		}
		seen[entry.Version] = true
		names := map[string]bool{}
		for _, name := range []string{entry.Components.Agent, entry.Components.OpenResty, entry.Components.Filebeat} {
			if !licenseproto.ValidReleaseName(name) || names[name] {
				return nil, ErrUnavailable
			}
			names[name] = true
		}
	}
	return &Catalog{root: filepath.Dir(path), key: bytes.Clone(key), entries: cfg.Releases, seen: map[string]string{}}, nil
}
func (c *Catalog) Configured() bool { return c != nil }

// VerificationKeySHA256 binds the bootstrap key to the catalogue's actual trust root.
func (c *Catalog) VerificationKeySHA256() string {
	if c == nil {
		return ""
	}
	raw, err := x509.MarshalPKIXPublicKey(c.key)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
func (c *Catalog) List() ([]Release, error) {
	result := []Release{}
	if c == nil {
		return result, nil
	}
	for _, entry := range c.entries {
		r, err := c.verify(entry)
		if err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, nil
}
func (c *Catalog) Get(version string) (Release, error) {
	if c != nil {
		for _, entry := range c.entries {
			if entry.Version == version {
				return c.verify(entry)
			}
		}
	}
	return Release{}, ErrUnavailable
}
func (c *Catalog) verify(entry Entry) (Release, error) {
	result := Release{}
	path := filepath.Join(c.root, entry.Version)
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return result, ErrUnavailable
	}
	raw, err := readRegular(filepath.Join(path, "manifest.json"), licenseproto.MaxDocumentBytes)
	if err != nil {
		return result, ErrUnavailable
	}
	signed, err := licenseproto.DecodeSignedRelease(raw)
	if err != nil {
		return result, ErrUnavailable
	}
	manifest, err := licenseproto.VerifyRelease(signed, c.key)
	if err != nil || manifest.Version != entry.Version {
		return result, ErrUnavailable
	}
	canonical, err := manifest.Canonical()
	if err != nil {
		return result, ErrUnavailable
	}
	digest := sha256.Sum256(canonical)
	result = Release{Version: manifest.Version, MinimumUpgradeVersion: manifest.MinimumUpgradeVersion, Channel: manifest.Channel, ManifestSHA256: hex.EncodeToString(digest[:]), Files: []Artifact{}}
	files := map[string]licenseproto.ReleaseFile{}
	for _, file := range manifest.Files {
		files[file.Name] = file
	}
	for _, component := range []struct{ role, name string }{{"agent", entry.Components.Agent}, {"openresty", entry.Components.OpenResty}, {"filebeat", entry.Components.Filebeat}} {
		file, ok := files[component.name]
		if !ok || !verifyFile(filepath.Join(path, file.Name), file) {
			return Release{}, ErrUnavailable
		}
		result.Files = append(result.Files, Artifact{Component: component.role, Name: file.Name, SHA256: file.SHA256, Size: file.Size})
	}
	// An already observed version cannot silently acquire a new signed manifest.
	c.mu.Lock()
	defer c.mu.Unlock()
	if prior, ok := c.seen[result.Version]; ok && prior != result.ManifestSHA256 {
		return Release{}, ErrUnavailable
	}
	c.seen[result.Version] = result.ManifestSHA256
	return result, nil
}
func openRegular(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0022 != 0 {
		return nil, ErrUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(before, actual) || !actual.Mode().IsRegular() || actual.Mode().Perm()&0022 != 0 {
		return nil, errors.Join(ErrUnavailable, f.Close())
	}
	return f, nil
}
func readRegular(path string, limit int64) (_ []byte, err error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, ErrUnavailable
	}
	return raw, nil
}
func verifyFile(path string, expected licenseproto.ReleaseFile) (ok bool) {
	f, err := openRegular(path)
	if err != nil {
		return false
	}
	defer func() {
		if f.Close() != nil {
			ok = false
		}
	}()
	info, err := f.Stat()
	if err != nil || info.Size() != expected.Size {
		return false
	}
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(f, expected.Size+1))
	return err == nil && size == expected.Size && hex.EncodeToString(hash.Sum(nil)) == expected.SHA256
}
