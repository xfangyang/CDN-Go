package crypto

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// M1-01：轮换、随机 nonce、用途隔离和错误钥均不得降级为明文。 / Rotation, nonces, purposes and unavailable keys never permit plaintext fallback.
func TestM101KeyringRotationAndFailClosed(t *testing.T) {
	oldKey := bytes.Repeat([]byte{0x11}, 32) // 测试专用 / Test only.
	newKey := bytes.Repeat([]byte{0x22}, 32)
	old, err := NewKeyring("test-old", map[string][]byte{"test-old": oldKey})
	require.NoError(t, err)
	secret := []byte("test-only-secret")
	a, err := old.Seal("binding:9007199254740993", secret)
	require.NoError(t, err)
	b, err := old.Seal("binding:9007199254740993", secret)
	require.NoError(t, err)
	require.NotEqual(t, a, b)
	require.NotContains(t, a, string(secret))
	rotated, err := NewKeyring("test-new", map[string][]byte{"test-old": oldKey, "test-new": newKey})
	require.NoError(t, err)
	plain, err := rotated.Open("binding:9007199254740993", a)
	require.NoError(t, err)
	require.Equal(t, secret, plain)
	c, err := rotated.Seal("binding:9007199254740993", secret)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(c, "enc:v1:test-new:"))
	_, err = old.Open("binding:9007199254740993", c)
	require.Error(t, err)
	for _, pair := range [][2]string{{"another-purpose", a}, {"binding:9007199254740993", "test-only-plaintext"}, {"binding:9007199254740993", a[:len(a)-5] + "AAAAA"}, {"binding:9007199254740993", "enc:v1:test-old:AA"}} {
		_, err = rotated.Open(pair[0], pair[1])
		require.Error(t, err)
	}
	wrong, err := NewKeyring("test-old", map[string][]byte{"test-old": newKey})
	require.NoError(t, err)
	_, err = wrong.Open("binding:9007199254740993", a)
	require.Error(t, err)
	var missing *Keyring
	_, err = missing.Seal("purpose", secret)
	require.Error(t, err)
	_, err = missing.Open("purpose", a)
	require.Error(t, err)
	old.random = bytes.NewReader(nil)
	_, err = old.Seal("purpose", secret)
	require.Error(t, err)
	for _, keys := range []map[string][]byte{nil, {"test-old": {1}}, {"other": oldKey}, {"test-old": oldKey, "b": newKey, "c": newKey}} {
		_, err = NewKeyring("test-old", keys)
		require.Error(t, err)
	}
}

// M1-01：0600 文件强制要求；错误信息不包含密钥内容。 / Require a private key file and keep its contents out of diagnostics.
func TestM101KeyringFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test-only-keys.json")
	_, err := LoadKeyringFile(path)
	require.Error(t, err)
	contents, err := json.Marshal(map[string]any{"active": "test", "keys": map[string][]byte{"test": bytes.Repeat([]byte{0x33}, 32)}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, contents, 0600))
	_, err = LoadKeyringFile(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, 0644))
	_, err = LoadKeyringFile(path)
	require.Error(t, err)
	require.NoError(t, os.Chmod(path, 0600))
	link := path + ".link"
	require.NoError(t, os.Symlink(path, link))
	_, err = LoadKeyringFile(link)
	require.Error(t, err)
	for _, invalid := range []string{`{"active":"test","keys":{"test":"test-only-not-base64"}}`, string(contents) + ` {}`, strings.Repeat("x", 16385), `{"active":"test","keys":{},"unknown":true}`} {
		require.NoError(t, os.WriteFile(path, []byte(invalid), 0600))
		_, err = LoadKeyringFile(path)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "test-only-not-base64")
	}
}
