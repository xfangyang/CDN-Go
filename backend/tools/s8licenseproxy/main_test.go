package main

import (
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The center rate-limits and audits by client address, so a visitor must not be able to forge it.
func TestProxyForwardsRealPeerAndVerifiesUpstream(t *testing.T) {
	var forwarded, realIP, host string
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded, realIP, host = r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-Ip"), r.Host
		_, _ = io.WriteString(w, "center")
	}))
	defer upstream.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: upstream.Certificate().Raw}), 0o600))

	handler, err := newProxy(upstream.URL, ca)
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodGet, "https://license.test:8081/healthz", nil)
	request.RemoteAddr = "203.0.113.7:5000"
	request.Header.Set("X-Forwarded-For", "127.0.0.1")
	request.Header.Set("X-Real-Ip", "127.0.0.1")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "center", recorder.Body.String())
	require.Equal(t, "203.0.113.7", forwarded)
	require.Empty(t, realIP)
	require.Equal(t, "license.test:8081", host)

	_, err = newProxy("http://127.0.0.1:1", ca)
	require.Error(t, err, "plain HTTP upstream is refused")
}
