//go:build !development || production

package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestM208ProductionIgnoresInsecureCommunicationFlag_R_LIC_10(t *testing.T) {
	ctx, _, settings := m208ServerContext(t)
	settings.Communication.InsecureDevelopmentHttp = true
	settings.Communication.KeyFile += ".absent"
	_, err := NewMasterHTTPServers(ctx, http.NotFoundHandler(), nil)
	require.Error(t, err, "production cannot bypass missing communication TLS material")
}
