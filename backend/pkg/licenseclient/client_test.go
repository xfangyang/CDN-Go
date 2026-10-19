package licenseclient

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseproto"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clientGrant(now time.Time) licenseproto.Grant {
	return licenseproto.Grant{Schema: "v1", LicenseID: 1, CustomerName: "TEST ONLY", DeploymentID: "12345678-1234-4234-8234-123456789abc", BoundIP: "192.0.2.1", MachineCodeHash: strings.Repeat("a", 64), NodeLimit: 2, Features: []string{}, ValidFrom: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), GraceDays: 7, OfflineLeaseUntil: now.Add(72 * time.Hour).Format(time.RFC3339), IssuedAt: now.Format(time.RFC3339), BindingGeneration: 2}
}

func TestM206AdditionalCAStillVerifiesTLS_R_LIC_10(t *testing.T) {
	transport, err := Transport("")
	require.NoError(t, err)
	require.Nil(t, transport)
	_, err = Transport(filepath.Join(t.TempDir(), "missing.pem"))
	require.Error(t, err)
	path := filepath.Join(t.TempDir(), "test-only-ca.pem")
	require.NoError(t, os.WriteFile(path, []byte("TEST ONLY invalid PEM"), 0600))
	_, err = Transport(path)
	require.Error(t, err)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	defer server.Close()
	raw := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.TLS.Certificates[0].Certificate[0]})
	require.NoError(t, os.WriteFile(path, raw, 0600))
	transport, err = Transport(path)
	require.NoError(t, err)
	client := &http.Client{Transport: transport, Timeout: time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Get(server.URL)
	require.NoError(t, err)
	require.Equal(t, 204, response.StatusCode)
	require.NoError(t, response.Body.Close())
}

type clientNonces struct{}

func (clientNonces) Claim(context.Context, string, string, time.Duration) (bool, error) {
	return true, nil
}
func TestM206TLSHMACAndStrictGrants_R_LIC_03_10(t *testing.T) {
	key, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	g := clientGrant(now)
	signed, err := licenseproto.SignGrant(g, private)
	require.NoError(t, err)
	credential := []byte(strings.Repeat("x", 32))
	status := 200
	body, _ := json.Marshal(signed)
	calls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NotContains(t, r.URL.String(), "TEST ONLY")
		if r.URL.Path == "/license/client/v1/check" {
			require.NoError(t, licenseproto.VerifyRequest(r.Context(), licenseproto.RequestSignature{Method: r.Method, Path: r.URL.Path, Body: raw, Deployment: r.Header.Get(licenseproto.HeaderDeployment), Timestamp: r.Header.Get(licenseproto.HeaderTimestamp), Nonce: r.Header.Get(licenseproto.HeaderNonce), Signature: r.Header.Get(licenseproto.HeaderSignature)}, g.DeploymentID, credential, now, clientNonces{}))
		}
		w.WriteHeader(status)
		_, err = w.Write(body)
		require.NoError(t, err)
	}))
	defer server.Close()
	client, err := New(server.URL, time.Second, key, server.Client().Transport, false)
	require.NoError(t, err)
	defer client.Close()
	client.Now = func() time.Time { return now }
	_, err = client.Activate(t.Context(), &pb.ActivateRequest{ActivationCode: "TEST ONLY fake", DeploymentId: g.DeploymentID})
	require.NoError(t, err)
	_, err = client.Check(t.Context(), g.DeploymentID, credential, &pb.CheckRequest{BindingGeneration: 1})
	require.NoError(t, err)
	for _, row := range []struct {
		status  int
		raw     string
		reason  string
		offline bool
	}{{503, `TEST ONLY upstream secret must not escape`, "LICENSE_SERVICE_UNAVAILABLE", true}, {403, `{"reason":"SUSPENDED","message":"TEST ONLY secret"}`, "SUSPENDED", false}, {400, `{"reason":"non-stable-secret"}`, "LICENSE_REQUEST_REJECTED", false}, {403, `{`, "LICENSE_RESPONSE_INVALID", false}, {200, `{`, "LICENSE_RESPONSE_INVALID", false}, {200, strings.Repeat("x", licenseproto.MaxDocumentBytes+1), "LICENSE_RESPONSE_INVALID", false}} {
		status = row.status
		body = []byte(row.raw)
		_, err = client.Activate(t.Context(), &pb.ActivateRequest{})
		require.EqualError(t, err, row.reason)
		require.Equal(t, row.offline, IsOffline(err))
		require.NotContains(t, err.Error(), "secret")
	}
	status = 200
	signed.Signature = strings.Repeat("a", 86)
	body, _ = json.Marshal(signed)
	_, err = client.Activate(t.Context(), &pb.ActivateRequest{})
	require.EqualError(t, err, "LICENSE_SIGNATURE_INVALID")
	untrusted, err := New(server.URL, time.Second, key, nil, false)
	require.NoError(t, err)
	defer untrusted.Close()
	_, err = untrusted.Activate(t.Context(), &pb.ActivateRequest{})
	require.True(t, IsOffline(err), "TLS verification must never be disabled")
	before := calls
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = client.Activate(ctx, &pb.ActivateRequest{})
	require.True(t, IsOffline(err))
	require.Equal(t, before, calls)
	client.Key = nil
	_, err = client.Activate(t.Context(), &pb.ActivateRequest{})
	require.EqualError(t, err, "LICENSE_KEY_NOT_CONFIGURED")
}
func TestM206URLTrustAndRedirect_R_LIC_10(t *testing.T) {
	for _, address := range []string{"", "http://example.invalid", "https://example.invalid/path", "https://user:pass@example.invalid", "https://example.invalid?token=x", "https://example.invalid/#x", "file:///tmp/test-only"} {
		_, err := New(address, time.Second, nil, nil, false)
		require.Error(t, err, address)
	}
	old := VerificationKey
	t.Cleanup(func() { VerificationKey = old })
	VerificationKey = ""
	key, err := BuildKey()
	require.NoError(t, err)
	require.Nil(t, key)
	VerificationKey = "not-a-valid-key"
	_, err = BuildKey()
	require.Error(t, err)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	VerificationKey = base64.RawURLEncoding.EncodeToString(pub)
	key, err = BuildKey()
	require.NoError(t, err)
	require.Equal(t, pub, key)
	calls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, "https://example.invalid/steal", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := New(server.URL, 0, pub, server.Client().Transport, false)
	require.NoError(t, err)
	defer client.Close()
	_, err = client.Activate(t.Context(), &pb.ActivateRequest{})
	require.Error(t, err)
	require.Equal(t, 1, calls, "redirect must not forward instance material")
}
