//go:build development && !production

package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestM208DevelopmentHTTPOnlyChangesCommunicationListener(t *testing.T) {
	ctx, _, settings := m208ServerContext(t)
	settings.Communication.InsecureDevelopmentHttp = true
	settings.Communication.KeyFile += ".absent"
	servers, err := NewMasterHTTPServers(ctx, http.NotFoundHandler(), nil)
	require.NoError(t, err)
	require.True(t, servers.listeners[0].tls, "R-SEC-01: portal HTTPS remains mandatory")
	require.False(t, servers.listeners[2].tls)
	settings.TlsKeyFile += ".absent"
	_, err = NewMasterHTTPServers(ctx, http.NotFoundHandler(), nil)
	require.Error(t, err)
}
