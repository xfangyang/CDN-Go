package configbundle

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
)

const HeaderSHA256 = "X-Config-SHA256"
const HeaderSignature = "X-Config-Signature"
const HeaderSchema = "X-Config-Schema-Version"

// Metadata binds the actual compressed wire bytes to their node and monotonically increasing version.
type Metadata struct {
	NodeID, Version uint64
	Schema          uint32
	SHA256          string
	Size            int64
	Signature       string
}

func (m Metadata) signingInput() ([]byte, error) {
	if m.NodeID == 0 || m.NodeID > 1<<63-1 || m.Version == 0 || m.Version > 1<<63-1 || m.Schema == 0 || !ValidSHA(m.SHA256) || m.Size <= 0 || m.Size > MaxCompressedBytes {
		return nil, ErrInvalid
	}
	return fmt.Appendf(nil, "cdn-go/config/v1\n%d\n%d\n%d\n%s\n%d", m.NodeID, m.Version, m.Schema, m.SHA256, m.Size), nil
}
func Sign(key ed25519.PrivateKey, m Metadata) (string, error) {
	raw, e := m.signingInput()
	if e != nil || len(key) != ed25519.PrivateKeySize {
		return "", ErrInvalid
	}
	return base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, raw)), nil
}
func Verify(key ed25519.PublicKey, m Metadata, wire []byte) error {
	raw, e := m.signingInput()
	if e != nil || len(key) != ed25519.PublicKeySize || int64(len(wire)) != m.Size || SHA256(wire) != m.SHA256 {
		return ErrInvalid
	}
	sig, e := base64.RawURLEncoding.DecodeString(m.Signature)
	if e != nil || base64.RawURLEncoding.EncodeToString(sig) != m.Signature || !ed25519.Verify(key, raw, sig) {
		return ErrInvalid
	}
	return nil
}
