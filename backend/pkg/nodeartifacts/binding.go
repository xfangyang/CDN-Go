package nodeartifacts

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"

	"cdn-go/pkg/licenseproto"
)

// Binding is a component's immutable repair identity, including seller proof. / U-050。
type Binding struct {
	Component      string                     `json:"component"`
	Version        string                     `json:"version"`
	ManifestSHA256 string                     `json:"manifest_sha256"`
	File           licenseproto.ReleaseFile   `json:"file"`
	Signed         licenseproto.SignedRelease `json:"signed"`
}

func (b Binding) Verify(key ed25519.PublicKey) error {
	if b.Component != "agent" && b.Component != "openresty" && b.Component != "filebeat" {
		return ErrUnavailable
	}
	m, e := licenseproto.VerifyRelease(b.Signed, key)
	if e != nil || m.Version != b.Version {
		return ErrUnavailable
	}
	raw, e := m.Canonical()
	if e != nil {
		return e
	}
	h := sha256.Sum256(raw)
	if hex.EncodeToString(h[:]) != b.ManifestSHA256 {
		return ErrUnavailable
	}
	for _, f := range m.Files {
		if f == b.File {
			return nil
		}
	}
	return ErrUnavailable
}

func (c *Catalog) Binding(version, component, digest string) (Binding, error) {
	r, e := c.Get(version)
	if e != nil || r.ManifestSHA256 != digest {
		return Binding{}, ErrUnavailable
	}
	for _, f := range r.Files {
		if f.Component != component {
			continue
		}
		d, e := c.Open(version, f.Name, digest)
		if e != nil {
			return Binding{}, e
		}
		if e = d.File.Close(); e != nil {
			return Binding{}, e
		}
		return Binding{Component: component, Version: version, ManifestSHA256: digest, File: licenseproto.ReleaseFile{Name: f.Name, SHA256: f.SHA256, Size: f.Size}, Signed: licenseproto.SignedRelease{Manifest: d.Manifest, Signature: d.Signature}}, nil
	}
	return Binding{}, ErrUnavailable
}
