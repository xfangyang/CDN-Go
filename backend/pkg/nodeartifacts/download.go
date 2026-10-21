package nodeartifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"cdn-go/pkg/licenseproto"
)

type Download struct {
	File      *os.File
	Artifact  Artifact
	Manifest  []byte
	Signature string
}

// Open revalidates the bound manifest and hashes the exact descriptor served. / U-038/U-039：只读可信三组件文件。
func (c *Catalog) Open(version, name, expectedManifest string) (result *Download, err error) {
	if !licenseproto.ValidReleaseName(name) {
		return nil, ErrUnavailable
	}
	release, err := c.Get(version)
	if err != nil || release.ManifestSHA256 != expectedManifest {
		return nil, ErrUnavailable
	}
	var file *Artifact
	for _, f := range release.Files {
		if f.Name == name {
			v := f
			file = &v
			break
		}
	}
	if file == nil {
		return nil, ErrUnavailable
	}
	raw, err := readRegular(filepath.Join(c.root, version, "manifest.json"), licenseproto.MaxDocumentBytes)
	if err != nil {
		return nil, err
	}
	signed, err := licenseproto.DecodeSignedRelease(raw)
	if err != nil {
		return nil, ErrUnavailable
	}
	manifest, err := licenseproto.VerifyRelease(signed, c.key)
	if err != nil {
		return nil, ErrUnavailable
	}
	canonical, err := manifest.Canonical()
	if err != nil {
		return nil, ErrUnavailable
	}
	h := sha256.Sum256(canonical)
	if hex.EncodeToString(h[:]) != expectedManifest {
		return nil, ErrUnavailable
	}
	f, err := openRegular(filepath.Join(c.root, version, name))
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, f.Close())
		}
	}()
	info, err := f.Stat()
	if err != nil || info.Size() != file.Size {
		return nil, ErrUnavailable
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, file.Size+1))
	if err != nil || n != file.Size || hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		return nil, ErrUnavailable
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return &Download{File: f, Artifact: *file, Manifest: canonical, Signature: signed.Signature}, nil
}
