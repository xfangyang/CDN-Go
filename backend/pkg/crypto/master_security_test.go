package crypto

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestM208PrivateFilesAndIndependentFileSigner(t *testing.T) {
	root := bytes.Repeat([]byte{42}, 32) // TEST ONLY root material.
	path := filepath.Join(t.TempDir(), "test-only.key")
	_, err := ReadPrivateFile(path, 32)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, root, 0600))
	loaded, err := ReadPrivateFile(path, 32)
	require.NoError(t, err)
	require.Equal(t, root, loaded)
	signer, err := NewFileURLSigner(loaded)
	require.NoError(t, err)
	signature, err := signer.SignData("/TEST-ONLY/file|9999999999")
	require.NoError(t, err)
	for _, active := range []string{"test-old", "test-new"} {
		key := bytes.Repeat([]byte{byte(len(active))}, 32)
		data, e := NewKeyring(active, map[string][]byte{active: key})
		require.NoError(t, e)
		_, e = data.Seal("test-only-purpose", []byte("TEST ONLY confidential payload"))
		require.NoError(t, e)
		require.True(t, signer.VerifyData("/TEST-ONLY/file|9999999999", signature), "data rotation must not revoke a file URL")
	}
	require.False(t, signer.VerifyData("/TEST-ONLY/different|9999999999", signature))
	other, err := NewFileURLSigner(bytes.Repeat([]byte{43}, 32))
	require.NoError(t, err)
	require.False(t, other.VerifyData("/TEST-ONLY/file|9999999999", signature))
	_, err = NewFileURLSigner(root[:31])
	require.Error(t, err)
	_, err = (*FileURLSigner)(nil).SignData("test-only")
	require.Error(t, err)
	require.NoError(t, os.Chmod(path, 0644))
	_, err = ReadPrivateFile(path, 32)
	require.Error(t, err)
	require.NoError(t, os.Chmod(path, 0600))
	link := filepath.Join(t.TempDir(), "test-only-link")
	require.NoError(t, os.Symlink(path, link))
	_, err = ReadPrivateFile(link, 32)
	require.Error(t, err)
	_, err = ReadPrivateFile(path, 31)
	require.Error(t, err)
	_, err = ReadPrivateFile(filepath.Dir(path), 4096)
	require.Error(t, err)
}
