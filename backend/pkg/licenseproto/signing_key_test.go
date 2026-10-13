package licenseproto

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestM103SigningKeyFile(t *testing.T) {
	seed := sha256.Sum256([]byte("TEST ONLY signing key file"))
	key := ed25519.NewKeyFromSeed(seed[:])
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	content := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	path := filepath.Join(t.TempDir(), "test-only.pem")
	require.NoError(t, os.WriteFile(path, content, 0600))
	loaded, err := LoadSigningKey(path)
	require.NoError(t, err)
	require.Equal(t, key, loaded)
	require.NoError(t, os.Chmod(path, 0644))
	_, err = LoadSigningKey(path)
	require.Error(t, err)
	require.NoError(t, os.Chmod(path, 0600))
	link := path + ".link"
	require.NoError(t, os.Symlink(path, link))
	_, err = LoadSigningKey(link)
	require.Error(t, err)
	for _, data := range [][]byte{[]byte("TEST ONLY invalid"), append(append([]byte{}, content...), content...), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("invalid DER")})} {
		require.NoError(t, os.WriteFile(path, data, 0600))
		_, err = LoadSigningKey(path)
		require.Error(t, err)
	}
	_, err = LoadSigningKey(path + ".missing")
	require.Error(t, err)
}
