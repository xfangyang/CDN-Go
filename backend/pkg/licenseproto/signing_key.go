package licenseproto

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
)

// LoadSigningKey 只加载 0600 普通文件中的 Ed25519 PKCS#8 私钥。 / Load only a regular 0600 Ed25519 PKCS#8 key file.
func LoadSigningKey(path string) (_ ed25519.PrivateKey, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("license signing key file unavailable")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 16384 {
		return nil, fmt.Errorf("license signing key must be a regular 0600 file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open license signing key")
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("license signing key changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(raw) > 16384 {
		return nil, ErrKey
	}
	defer clear(raw)
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 || len(block.Headers) != 0 {
		return nil, ErrKey
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, ErrKey
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, ErrKey
	}
	return key, nil
}
