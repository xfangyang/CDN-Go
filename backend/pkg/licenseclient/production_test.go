//go:build production

package licenseclient

import (
	"cdn-go/pkg/licenseproto"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
	"time"
)

func TestM206ProductionIgnoresInsecureAndMachineOverrides_R_LIC_02_10(t *testing.T) {
	_, err := New("http://127.0.0.1:1", time.Second, nil, nil, true)
	require.Error(t, err)
	t.Setenv("CDN_MASTER_TEST_MACHINE_DIR", t.TempDir())
	actual, e := MachineCode()
	expected, want := licenseproto.MachineCode(os.ReadFile)
	require.Equal(t, expected, actual)
	require.Equal(t, want == nil, e == nil)
}
