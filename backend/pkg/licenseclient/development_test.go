//go:build development && !production

package licenseclient

import (
	"cdn-go/pkg/licenseproto"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestM206DevelopmentHTTPRequiresExplicitSwitch_R_LIC_10(t *testing.T) {
	_, err := New("http://127.0.0.1:1", time.Second, nil, nil, false)
	require.Error(t, err)
	client, err := New("http://127.0.0.1:1", time.Second, nil, nil, true)
	require.NoError(t, err)
	client.Close()
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "etc"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "etc/machine-id"), []byte("TEST ONLY machine id"), 0600))
	t.Setenv("CDN_MASTER_TEST_MACHINE_DIR", root)
	actual, err := MachineCode()
	require.NoError(t, err)
	expected, err := licenseproto.MachineCode(func(path string) ([]byte, error) { return os.ReadFile(root + path) })
	require.NoError(t, err)
	require.Equal(t, expected, actual)
}
