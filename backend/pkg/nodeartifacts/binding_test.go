package nodeartifacts_test

import (
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/nodeartifacts"
	"github.com/stretchr/testify/require"
	"testing"
)

// U-050: component bindings retain the exact seller proof, not just version text.
func TestM310BindingProof(t *testing.T) {
	f, e := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, e)
	c, e := nodeartifacts.Load(f.ConfigFile, f.Public)
	require.NoError(t, e)
	r, e := c.Get(testnodeartifacts.Version)
	require.NoError(t, e)
	for _, component := range []string{"agent", "openresty", "filebeat"} {
		b, e := c.Binding(r.Version, component, r.ManifestSHA256)
		require.NoError(t, e)
		require.NoError(t, b.Verify(f.Public))
		b.File.Name = "wrong-component"
		require.Error(t, b.Verify(f.Public))
	}
	_, e = c.Binding(r.Version, "agent", "wrong-manifest")
	require.Error(t, e)
	_, e = c.Binding(r.Version, "unknown", r.ManifestSHA256)
	require.Error(t, e)
}
