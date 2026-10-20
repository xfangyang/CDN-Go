package appconfig

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestM208FileSigningRootRequiredAndSeparate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test-only-file-root.key")
	t.Setenv("CDN_MASTER_FILE_SIGNING_KEY_FILE", path)
	t.Setenv("CDN_GO_CRYPTO_KEY", "TEST ONLY legacy key must not enable file signing")
	_, err := MasterFileURLSigner()
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte{42}, 32), 0600))
	signer, err := MasterFileURLSigner()
	require.NoError(t, err)
	signature, err := signer.SignData("TEST ONLY file URL")
	require.NoError(t, err)
	t.Setenv("CDN_MASTER_KEYS_FILE", filepath.Join(t.TempDir(), "absent-data-keyring.json"))
	again, err := MasterFileURLSigner()
	require.NoError(t, err)
	require.True(t, again.VerifyData("TEST ONLY file URL", signature))
	require.NoError(t, os.Chmod(path, 0644))
	_, err = MasterFileURLSigner()
	require.Error(t, err)
}
