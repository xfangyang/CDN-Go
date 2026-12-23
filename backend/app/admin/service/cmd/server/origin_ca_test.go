package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// U-065: HTTPS upstreams are verified against real roots; a configured file that cannot be
// used stops the start instead of silently dropping websites.
func TestU065ConfiguredOriginCA(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.pem")
	t.Setenv("CDN_MASTER_ORIGIN_CA_FILE", missing)
	_, err := configuredOriginCA()
	require.ErrorContains(t, err, "ORIGIN_CA_UNREADABLE")

	bad := filepath.Join(t.TempDir(), "bad.pem")
	require.NoError(t, os.WriteFile(bad, []byte("TEST ONLY not a certificate"), 0o600))
	t.Setenv("CDN_MASTER_ORIGIN_CA_FILE", bad)
	_, err = configuredOriginCA()
	require.ErrorContains(t, err, "ORIGIN_CA_INVALID")

	t.Setenv("CDN_MASTER_ORIGIN_CA_FILE", "")
	bundle, err := configuredOriginCA()
	require.NoError(t, err)
	assert.Contains(t, bundle, "BEGIN CERTIFICATE", "the system bundle is the default")
}
