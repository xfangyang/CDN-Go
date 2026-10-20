package server

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/internal/testtls"
	"cdn-go/pkg/routepolicy"
	"github.com/stretchr/testify/require"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
)

func m208FreeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}

func m208ServerContext(t *testing.T) (*bootstrap.Context, testtls.Material, *cdnConf.MasterPortal) {
	t.Helper()
	material, err := testtls.Write(t.TempDir(), "admin.cdn.test", "user.cdn.test")
	require.NoError(t, err)
	ctx := bootstrap.NewContextWithParam(t.Context(), nil, &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Addr: m208FreeAddress(t)}}}, bLogger.NopLogger())
	settings := &cdnConf.MasterPortal{AdminDomain: "ADMIN.cdn.TEST.", UserDomain: "user.cdn.test", HttpAddress: m208FreeAddress(t), TlsCertFile: material.CertFile, TlsKeyFile: material.KeyFile, Communication: &cdnConf.MasterCommunication{Address: m208FreeAddress(t), CaFile: material.CAFile, CertFile: material.CertFile, KeyFile: material.KeyFile}}
	ctx.SetCustomConfig("portal", &cdnConf.MasterPortalConfig{Portal: settings})
	return ctx, material, settings
}

func TestM208_R_SEC_01_OriginGuardRejectsAuthorityAndPortalConfusion(t *testing.T) {
	origins := portalOrigins{admin: "admin.cdn.test", user: "user.cdn.test", httpsPort: "18441", httpPort: "18080", ssePath: "/test-only-events"}
	handler := origins.guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }), false)
	for _, tc := range []struct {
		host, sni, path string
		want            int
	}{
		{"admin.cdn.test:18441", "admin.cdn.test", "/api/admin/v1/overview", 204},
		{"admin.cdn.test:18441", "admin.cdn.test", "/test-only-events", 204},
		{"user.cdn.test:18441", "user.cdn.test", "/test-only-events", 404},
		{"user.cdn.test:18441", "user.cdn.test", "/api/user/v1/overview", 204},
		{"127.0.0.1:18441", "admin.cdn.test", "/api/admin/v1/overview", 404},
		{"[::1]:18441", "admin.cdn.test", "/admin/", 404},
		{"unknown.cdn.test:18441", "unknown.cdn.test", "/admin/", 404},
		{"admin.cdn.test:443", "admin.cdn.test", "/admin/", 404},
		{"admin.cdn.test:18441", "user.cdn.test", "/admin/", 404},
		{"admin.cdn.test:18441", "", "/admin/", 404},
		{"user.cdn.test:18441", "user.cdn.test", "/admin/", 404},
		{"user.cdn.test:18441", "user.cdn.test", "/api/admin/v1/captcha", 404},
		{"admin.cdn.test:18441", "admin.cdn.test", "/api/user/v1/captcha", 404},
		{"user.cdn.test:18441", "user.cdn.test", "/agent/v1/register", 404},
		{"user.cdn.test:18441", "user.cdn.test", "/monitor/v1/report", 404},
		{"user.cdn.test:18441", "user.cdn.test", "/debug/pprof/", 404},
	} {
		t.Run(tc.host+tc.path+tc.sni, func(t *testing.T) {
			r := httptest.NewRequest("GET", "https://"+tc.host+tc.path, nil)
			r.TLS = &tls.ConnectionState{ServerName: tc.sni}
			r.Header.Set("Forwarded", "host=admin.cdn.test:18441;proto=https")
			r.Header.Set("X-Forwarded-Host", "admin.cdn.test:18441")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			require.Equal(t, tc.want, w.Code)
			if tc.want == http.StatusNotFound {
				require.Contains(t, w.Header().Get("Content-Type"), "application/json")
				require.Contains(t, w.Body.String(), `"code":404`)
			}
		})
	}
	for _, domain := range []string{"127.0.0.1", "127.1", "[::1]", "admin.test:443", "https://admin.test", "*.test", "bad..test", "-bad.test", "bad_.test", " admin.test"} {
		_, err := normalizePortalDomain(domain)
		require.Error(t, err, domain)
	}
	redirect := origins.guard(nil, true)
	for _, authority := range []string{"admin.cdn.test:18080", "evil.invalid:18080", "127.0.0.1:18080"} {
		r := httptest.NewRequest("GET", "http://"+authority+"/admin/?test-only=1", nil)
		w := httptest.NewRecorder()
		redirect.ServeHTTP(w, r)
		if strings.HasPrefix(authority, "admin.") {
			require.Equal(t, 308, w.Code)
			require.Equal(t, "https://admin.cdn.test:18441/admin/?test-only=1", w.Header().Get("Location"))
		} else {
			require.Equal(t, 404, w.Code)
			require.Empty(t, w.Header().Get("Location"))
		}
	}
}

func TestM208RealIndependentTLSListenersAndHostSNIMatrix(t *testing.T) {
	ctx, material, settings := m208ServerContext(t)
	server, err := NewMasterHTTPServers(ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, e := io.WriteString(w, "TEST ONLY portal response")
		if e != nil {
			t.Errorf("write test response: %v", e)
		}
	}), nil)
	require.NoError(t, err)
	admin, user := server.PortalDomains()
	require.True(t, server.listeners[0].server.Protocols.HTTP1())
	require.False(t, server.listeners[0].server.Protocols.HTTP2(), "R-SEC-01: strict SNI origins must not coalesce")
	require.Equal(t, "admin.cdn.test", admin)
	require.Equal(t, "user.cdn.test", user)
	done := make(chan error, 1)
	go func() { done <- server.Start(ctx.Context()) }()
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, server.Stop(stop))
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-stop.Done():
			t.Error("master listeners did not stop")
		}
	})
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: material.Roots}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	httpsPort, err := listenerPort(ctx.GetConfig().GetServer().GetRest().GetAddr())
	require.NoError(t, err)
	endpoint := "https://admin.cdn.test:" + httpsPort + "/api/admin/v1/captcha"
	require.Eventually(t, func() bool {
		response, e := client.Get(endpoint)
		if e != nil {
			return false
		}
		defer func() { require.NoError(t, response.Body.Close()) }()
		return response.StatusCode == 200
	}, 5*time.Second, 20*time.Millisecond)
	for _, tc := range []struct {
		host, path string
		code       int
	}{{"admin.cdn.test", "/api/admin/v1/overview", 200}, {"user.cdn.test", "/api/user/v1/overview", 200}, {"user.cdn.test", "/api/admin/v1/captcha", 404}, {"admin.cdn.test", "/agent/v1/register", 404}, {"127.0.0.1", "/admin/", 404}} {
		response, e := client.Get("https://" + net.JoinHostPort(tc.host, httpsPort) + tc.path)
		require.NoError(t, e)
		require.Equal(t, tc.code, response.StatusCode)
		require.NoError(t, response.Body.Close())
	}
	commPort, err := listenerPort(settings.Communication.Address)
	require.NoError(t, err)
	for _, path := range []string{"/", "/admin/", "/api/admin/v1/captcha", "/api/user/v1/captcha", "/events", "/agent/v1/register", "/monitor/v1/report", "/debug/pprof/"} {
		response, e := client.Get("https://127.0.0.1:" + commPort + path)
		require.NoError(t, e)
		require.Equal(t, 404, response.StatusCode, path)
		require.NotContains(t, response.Header.Get("Content-Type"), "text/html")
		require.NoError(t, response.Body.Close())
	}
	httpPort, err := listenerPort(settings.HttpAddress)
	require.NoError(t, err)
	response, err := client.Get("http://admin.cdn.test:" + httpPort + "/admin/?test-only=1")
	require.NoError(t, err)
	require.Equal(t, 308, response.StatusCode)
	require.Equal(t, "https://admin.cdn.test:"+httpsPort+"/admin/?test-only=1", response.Header.Get("Location"))
	require.NoError(t, response.Body.Close())
}

func TestM208TLSConfigurationInventoryAndBindFailuresCloseAllPorts(t *testing.T) {
	for _, kind := range []string{"missing", "permissions", "domain", "ca", "duplicate", "inventory"} {
		t.Run(kind, func(t *testing.T) {
			ctx, _, settings := m208ServerContext(t)
			var actual []routepolicy.Endpoint
			switch kind {
			case "missing":
				settings.TlsKeyFile += ".absent"
			case "permissions":
				require.NoError(t, os.Chmod(settings.TlsKeyFile, 0644))
			case "domain":
				settings.AdminDomain = "uncovered.cdn.test"
			case "ca":
				settings.Communication.CaFile = settings.Communication.CertFile
			case "duplicate":
				settings.Communication.Address = settings.HttpAddress
			case "inventory":
				actual = []routepolicy.Endpoint{{Method: "POST", Path: "/agent/v1/register"}}
			}
			_, err := NewMasterHTTPServers(ctx, http.NotFoundHandler(), actual)
			require.Error(t, err)
		})
	}
	ctx, _, settings := m208ServerContext(t)
	occupied, err := net.Listen("tcp", settings.Communication.Address)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, occupied.Close()) })
	server, err := NewMasterHTTPServers(ctx, http.NotFoundHandler(), nil)
	require.NoError(t, err)
	require.Error(t, server.Start(ctx.Context()))
	for _, address := range []string{ctx.GetConfig().GetServer().GetRest().GetAddr(), settings.HttpAddress} {
		listener, e := net.Listen("tcp", address)
		require.NoError(t, e, "failed communication bind must release prior listeners")
		require.NoError(t, listener.Close())
	}
}
