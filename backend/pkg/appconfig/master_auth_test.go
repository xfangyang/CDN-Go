package appconfig

import (
	"bytes"
	"cdn-go/pkg/password"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestM201RandomInitialPassword_R_AUTH_05(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "initial.txt")
	t.Setenv("CDN_MASTER_INITIAL_ADMIN_FILE", path)
	first, err := MasterInitialPassword()
	require.NoError(t, err)
	defer clear(first)
	require.GreaterOrEqual(t, len(first), 36)
	require.NoError(t, password.ValidateComplexity(string(first), password.DefaultMinLen))
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	again, err := MasterInitialPassword()
	require.NoError(t, err)
	defer clear(again)
	require.True(t, bytes.Equal(first, again))
	require.NoError(t, os.Chmod(path, 0644))
	_, err = MasterInitialPassword()
	require.Error(t, err)
	link := filepath.Join(t.TempDir(), "initial-link")
	require.NoError(t, os.Symlink(path, link))
	t.Setenv("CDN_MASTER_INITIAL_ADMIN_FILE", link)
	_, err = MasterInitialPassword()
	require.Error(t, err)
	invalid := filepath.Join(t.TempDir(), "invalid")
	require.NoError(t, os.WriteFile(invalid, []byte("fake-invalid"), 0600))
	t.Setenv("CDN_MASTER_INITIAL_ADMIN_FILE", invalid)
	_, err = MasterInitialPassword()
	require.Error(t, err)
}

func TestM201MasterKeyringRequired_R_AUTH_02(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test-only-keys.json")
	t.Setenv("CDN_MASTER_KEYS_FILE", path)
	_, err := MasterKeyring()
	require.Error(t, err)
	raw, err := json.Marshal(map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": bytes.Repeat([]byte{1}, 32)}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	keyring, err := MasterKeyring()
	require.NoError(t, err)
	cipher, err := keyring.Seal("master:totp:0:42", []byte("test-only-totp"))
	require.NoError(t, err)
	_, err = keyring.Open("master:totp:0:43", cipher)
	require.Error(t, err)
	require.NoError(t, os.Chmod(path, 0644))
	_, err = MasterKeyring()
	require.Error(t, err)
}
