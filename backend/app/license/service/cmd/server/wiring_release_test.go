package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// M1-07: independent 0600 seller key, bounded local storage and configurable token expiry.
func TestM107ReleaseConfiguration(t *testing.T) {
	seed := sha256.Sum256([]byte("TEST ONLY wiring release key"))
	key := ed25519.NewKeyFromSeed(seed[:])
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "test-only-release.pem")
	require.NoError(t, os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600))
	t.Setenv("CDN_LICENSE_RELEASE_KEY_FILE", file)
	t.Setenv("CDN_LICENSE_RELEASE_DIR", t.TempDir())
	t.Setenv("CDN_LICENSE_RELEASE_MAX_BYTES", "1024")
	t.Setenv("CDN_LICENSE_DOWNLOAD_TOKEN_TTL", "2m")
	_, _, err = releaseServices(nil, key.Public().(ed25519.PublicKey), nil)
	require.ErrorContains(t, err, "must be different")
	grantSeed := sha256.Sum256([]byte("TEST ONLY wiring grant key"))
	grant := ed25519.NewKeyFromSeed(grantSeed[:]).Public().(ed25519.PublicKey)
	s, close, err := releaseServices(nil, grant, nil)
	require.NoError(t, err)
	require.Equal(t, int64(1024), s.UploadLimit)
	require.Equal(t, "2m0s", s.Downloads.TTL.String())
	require.NoError(t, close())
	for _, env := range []string{"CDN_LICENSE_RELEASE_MAX_BYTES", "CDN_LICENSE_DOWNLOAD_TOKEN_TTL"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "invalid")
			_, _, err := releaseServices(nil, grant, nil)
			require.Error(t, err)
		})
	}
	require.NoError(t, os.Chmod(file, 0644))
	_, _, err = releaseServices(nil, grant, nil)
	require.Error(t, err)
}
