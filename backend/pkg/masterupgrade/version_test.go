package masterupgrade

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// M9-02 / §15.4: minimum <= current < target in SemVer order.
func TestM902Admit(t *testing.T) {
	for _, ok := range [][3]string{
		{"0.0.0", "0.9.1", "1.0.0"},
		{"1.9.0", "1.9.0", "1.10.0"},
		{"0.9.0", "1.0.0-rc.1+a", "1.0.0"},
	} {
		require.NoError(t, Admit(ok[0], ok[1], ok[2]), ok)
	}
	for _, bad := range [][3]string{
		{"0.0.0", "1.0.0", "1.0.0"},     // same version
		{"0.0.0", "1.0.1", "1.0.0"},     // downgrade
		{"0.0.0", "1.0.0+a", "1.0.0+b"}, // build metadata has no order
		{"1.9.0", "1.8.0", "1.10.0"},    // below the signed minimum
		{"0.0.0", "dev", "1.0.0"},
		{"0.0.0", "1.0.0", "v1.0.1"},
		{"", "1.0.0", "1.0.1"},
	} {
		require.ErrorIs(t, Admit(bad[0], bad[1], bad[2]), ErrVersion, bad)
	}
}
