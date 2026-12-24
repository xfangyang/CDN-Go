package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cdn-go/pkg/acmeclient"
	"github.com/stretchr/testify/require"
)

// issue makes a certificate; with a nil parent it is self-signed.
func issue(t *testing.T, name string, domains []string, notAfter time.Time, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (string, string, *x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, DNSNames: domains,
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: notAfter, BasicConstraintsValid: true, IsCA: domains == nil}
	if domains == nil {
		template.KeyUsage = x509.KeyUsageCertSign
	}
	if parent == nil {
		parent, parentKey = template, key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})), parsed, key
}

var portalTestDomains = []string{"admin.example.invalid", "user.example.invalid"}

func portalFixture(t *testing.T) (*portalCertificate, func(notAfter time.Time) (string, string)) {
	t.Helper()
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	cert, key, _, _ := issue(t, "TEST ONLY installer", portalTestDomains, time.Now().Add(365*24*time.Hour), nil, nil)
	require.NoError(t, os.WriteFile(certFile, []byte(cert), 0o600))
	require.NoError(t, os.WriteFile(keyFile, []byte(key), 0o600))
	initial, _, err := loadRenewableTLS(certFile, keyFile)
	require.NoError(t, err)
	_, _, ca, caKey := issue(t, "TEST ONLY CA", nil, time.Now().Add(365*24*time.Hour), nil, nil)
	signed := func(notAfter time.Time) (string, string) {
		cert, key, _, _ := issue(t, portalTestDomains[0], portalTestDomains, notAfter, ca, caKey)
		return cert, key
	}
	p := newPortalCertificate(portalACME{directory: "https://acme.example.invalid/directory"}, certFile, keyFile, initial, portalTestDomains, func(string) {})
	return p, signed
}

// M9-01 / §15.2 step 7 / R-SEC-01: the challenge is answered only for the portal
// domains; the issued certificate is stored privately and served at once.
func TestM901PortalCertificateOverHTTP01(t *testing.T) {
	p, signed := portalFixture(t)
	require.True(t, p.due(time.Now()), "the installer's self-signed certificate is replaced")
	origins := portalOrigins{admin: portalTestDomains[0], user: portalTestDomains[1], httpsPort: "443", httpPort: "80"}
	redirect := p.handler(origins, origins.guard(nil, true))
	get := func(host, path string) (int, string) {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "http://placeholder"+path, nil)
		request.Host = host
		redirect.ServeHTTP(response, request)
		return response.Code, response.Body.String()
	}
	const path = acmeChallengePrefix + "TEST-ONLY-token"
	var orders []acmeclient.Request
	p.obtain = func(ctx context.Context, request acmeclient.Request) (acmeclient.Result, error) {
		orders = append(orders, request)
		require.NoError(t, request.HTTP01.Present(ctx, request.Domains[0], "TEST-ONLY-token", "TEST-ONLY-authorization"))
		for _, host := range portalTestDomains {
			code, body := get(host, path)
			require.Equal(t, http.StatusOK, code, host)
			require.Equal(t, "TEST-ONLY-authorization", body)
		}
		for _, host := range []string{"other.example.invalid", "admin.example.invalid:8080", "192.0.2.1"} {
			code, _ := get(host, path)
			require.Equal(t, http.StatusNotFound, code, host)
		}
		code, _ := get(portalTestDomains[0], acmeChallengePrefix+"unknown")
		require.Equal(t, http.StatusNotFound, code)
		require.NoError(t, request.HTTP01.CleanUp(ctx, request.Domains[0], "TEST-ONLY-token", "TEST-ONLY-authorization"))
		code, _ = get(portalTestDomains[0], path)
		require.Equal(t, http.StatusNotFound, code, "answered only while the order runs")
		cert, key := signed(time.Now().Add(90 * 24 * time.Hour))
		return acmeclient.Result{CertificatePEM: cert, PrivateKeyPEM: key, Account: acmeclient.Account{KeyPEM: "TEST ONLY account", Registration: "{}"}}, nil
	}
	before, err := p.get(&tls.ClientHelloInfo{})
	require.NoError(t, err)
	require.NoError(t, p.renew(t.Context()))
	require.Equal(t, portalTestDomains, orders[0].Domains)
	after, err := p.get(&tls.ClientHelloInfo{})
	require.NoError(t, err)
	require.NotEqual(t, before.Certificate[0], after.Certificate[0])
	require.False(t, p.due(time.Now()))
	stored, _, err := loadPrivateTLS(p.certFile, p.keyFile)
	require.NoError(t, err)
	require.Equal(t, after.Certificate[0], stored.Certificate[0])
	for _, file := range []string{p.certFile, p.keyFile, p.accountFile} {
		info, err := os.Stat(file)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm(), file)
	}
	// Other paths still follow the portal redirect.
	code, _ := get(portalTestDomains[1], "/login")
	require.Equal(t, http.StatusPermanentRedirect, code)
	// The stored account is used again.
	require.NoError(t, p.renew(t.Context()))
	require.Equal(t, "TEST ONLY account", orders[1].Account.KeyPEM)
}

// M9-01: renewal starts 30 days before expiry, and a failed order keeps the old pair.
func TestM901PortalCertificateRenewalWindowAndFailure(t *testing.T) {
	p, signed := portalFixture(t)
	for days, due := range map[int]bool{90: false, 29: true} {
		cert, key := signed(time.Now().Add(time.Duration(days) * 24 * time.Hour))
		pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
		require.NoError(t, err)
		p.current.Store(&pair)
		require.Equal(t, due, p.due(time.Now()), days)
	}
	p.domains = append([]string{"new.example.invalid"}, portalTestDomains...)
	require.True(t, p.due(time.Now()), "a changed domain needs a new certificate")
	old, err := os.ReadFile(p.certFile)
	require.NoError(t, err)
	p.obtain = func(context.Context, acmeclient.Request) (acmeclient.Result, error) {
		return acmeclient.Result{Account: acmeclient.Account{KeyPEM: "TEST ONLY account"}}, errors.New("TEST ONLY rejected")
	}
	require.ErrorContains(t, p.renew(t.Context()), "rejected")
	current, err := os.ReadFile(p.certFile)
	require.NoError(t, err)
	require.Equal(t, old, current)
	require.FileExists(t, p.accountFile, "a registered account is not registered again")
}

// M9-01: a replacement stopped between its two renames still starts.
func TestM901PortalCertificateInterruptedReplacement(t *testing.T) {
	p, signed := portalFixture(t)
	cert, key := signed(time.Now().Add(90 * 24 * time.Hour))
	require.NoError(t, os.WriteFile(p.certFile+pendingSuffix, []byte(cert), 0o600))
	require.NoError(t, os.WriteFile(p.keyFile, []byte(key), 0o600))
	require.NoError(t, completeSwap(p.certFile, p.keyFile))
	_, _, err := loadPrivateTLS(p.certFile, p.keyFile)
	require.NoError(t, err)
	// Stopped before either rename: the old pair stays, the leftovers go.
	require.NoError(t, os.WriteFile(p.certFile+pendingSuffix, []byte(cert), 0o600))
	require.NoError(t, os.WriteFile(p.keyFile+pendingSuffix, []byte(key), 0o600))
	require.NoError(t, completeSwap(p.certFile, p.keyFile))
	require.NoFileExists(t, p.certFile+pendingSuffix)
	require.NoFileExists(t, p.keyFile+pendingSuffix)
}

// M9-01: an expired certificate is refused unless this process can renew it.
func TestM901ExpiredPortalCertificate(t *testing.T) {
	p, signed := portalFixture(t)
	cert, key := signed(time.Now().Add(-time.Hour))
	require.NoError(t, os.WriteFile(p.certFile, []byte(cert), 0o600))
	require.NoError(t, os.WriteFile(p.keyFile, []byte(key), 0o600))
	_, _, err := loadPrivateTLS(p.certFile, p.keyFile)
	require.Error(t, err)
	_, _, err = loadRenewableTLS(p.certFile, p.keyFile)
	require.NoError(t, err)
	t.Setenv("CDN_MASTER_PORTAL_ACME_DIRECTORY", "http://acme.example.invalid")
	_, err = portalACMEFromEnvironment()
	require.Error(t, err)
}
