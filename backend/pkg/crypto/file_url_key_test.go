package crypto

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"github.com/stretchr/testify/require"
	"testing"
)

// M0-04：文件签名与加密用途隔离、错误主密钥无效 / Separate signing and encryption purposes and reject wrong keys.
func TestM004FileURLKeySeparation(t *testing.T) {
	enc, err := NewEncryptor("fake-m004-primary-key-not-a-secret")
	require.NoError(t, err)
	const data = "/docs/fake.txt|2000000000"
	signature, err := enc.signFileURL(data)
	require.NoError(t, err)
	key, err := hkdf.Key(sha256.New, enc.key, nil, "cdn-go/file-url-sign/v1", 32)
	require.NoError(t, err)
	require.NotEqual(t, enc.key, key)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	require.Equal(t, hex.EncodeToString(mac.Sum(nil)), signature)
	for _, purpose := range []string{"", "cdn-go/file-url-sign/v2", "cdn-go/data-encrypt/v1"} {
		other, deriveErr := hkdf.Key(sha256.New, enc.key, nil, purpose, 32)
		require.NoError(t, deriveErr)
		mac = hmac.New(sha256.New, other)
		mac.Write([]byte(data))
		require.NotEqual(t, hex.EncodeToString(mac.Sum(nil)), signature)
	}
	mac = hmac.New(sha256.New, enc.key)
	mac.Write([]byte(data))
	require.NotEqual(t, hex.EncodeToString(mac.Sum(nil)), signature, "M0-02 direct master-key HMAC is no longer valid")
	wrong, err := NewEncryptor("fake-m004-different-key-not-a-secret")
	require.NoError(t, err)
	other, err := wrong.signFileURL(data)
	require.NoError(t, err)
	require.NotEqual(t, signature, other)
	ciphertext, err := enc.Encrypt("fake payload")
	require.NoError(t, err)
	plaintext, err := enc.Decrypt(ciphertext)
	require.NoError(t, err)
	require.Equal(t, "fake payload", plaintext)
	_, err = (&Encryptor{}).signFileURL(data)
	require.Error(t, err)
}
