package crypto

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// FileURLSigner owns a dedicated derived key, independent of data key rotation. / M2-08 文件 URL 的根材料单独装配。
type FileURLSigner struct{ key []byte }

func NewFileURLSigner(root []byte) (*FileURLSigner, error) {
	if len(root) != 32 {
		return nil, fmt.Errorf("file URL signing requires an independent 32-byte root")
	}
	key, err := hkdf.Key(sha256.New, root, nil, fileURLSigningInfo, sha256.Size)
	if err != nil {
		return nil, fmt.Errorf("derive file URL signing key: %w", err)
	}
	return &FileURLSigner{key: key}, nil
}

func (s *FileURLSigner) SignData(data string) (string, error) {
	if s == nil || len(s.key) != sha256.Size {
		return "", fmt.Errorf("file URL signer is unavailable")
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (s *FileURLSigner) VerifyData(data, signature string) bool {
	expected, err := s.SignData(data)
	return err == nil && hmac.Equal([]byte(expected), []byte(signature))
}
