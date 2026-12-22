package main

import (
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

type seen struct{ forwarded, realIP, host, sni string }

func upstream(t *testing.T, name string, got *seen) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = seen{r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-Ip"), r.Host, r.TLS.ServerName}
		_, _ = io.WriteString(w, name)
	}))
	t.Cleanup(server.Close)
	return server
}

// Each host reaches its own service with Host kept and SNI matching (the master's origin guard),
// and a visitor cannot forge the client address used for rate limits and audit.
func TestFrontRoutesByHostAndForwardsRealPeer(t *testing.T) {
	var atMaster, atLicense seen
	master, license := upstream(t, "master", &atMaster), upstream(t, "license", &atLicense)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: license.Certificate().Raw}), 0o600))
	roots := x509.NewCertPool()
	roots.AddCert(master.Certificate())

	// httptest certificates are valid for example.com, which stands in for the two master portals.
	handler, err := newFront(options{
		adminHost: "example.com", userHost: "user.example.com", licenseHost: "license.test",
		master: master.URL, license: license.URL, licenseCA: ca, masterRoots: roots,
	})
	require.NoError(t, err)

	call := func(url string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, url, nil)
		request.RemoteAddr = "203.0.113.7:5000"
		request.Header.Set("X-Forwarded-For", "127.0.0.1")
		request.Header.Set("X-Real-Ip", "127.0.0.1")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	admin := call("https://example.com/admin/")
	require.Equal(t, "master", admin.Body.String())
	require.Equal(t, seen{forwarded: "203.0.113.7", host: "example.com", sni: "example.com"}, atMaster)

	store := call("https://license.test/store")
	require.Equal(t, "license", store.Body.String())
	require.Equal(t, "203.0.113.7", atLicense.forwarded)
	require.Equal(t, "license.test", atLicense.host)
	require.Empty(t, atLicense.realIP)

	require.Equal(t, http.StatusNotFound, call("https://other.test/").Code)

	_, err = newFront(options{adminHost: "a", userHost: "u", licenseHost: "l", master: "http://127.0.0.1:1", license: license.URL, licenseCA: ca})
	require.Error(t, err, "plain HTTP upstream is refused")
}
