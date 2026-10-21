package client

import (
	"cdn-go/agent/internal/config"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type onlyNonce struct{}

func (onlyNonce) Claim(context.Context, uint64, string, time.Duration) (bool, error) {
	return true, nil
}
func TestM302TLSCAPinningAndSignedRawBody_R_LIC_10(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M302 CA"}, IsCA: true, BasicConstraintsValid: true, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "TEST ONLY M302 server"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	credential := []byte(strings.Repeat("T", 32))
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		id, err := agentproto.ParseID(r.Header.Get(agentproto.HeaderNodeID))
		if err != nil {
			t.Error(err)
		}
		request := agentproto.Request{NodeID: id, Method: r.Method, Path: r.URL.EscapedPath(), Timestamp: r.Header.Get(agentproto.HeaderTimestamp), Nonce: r.Header.Get(agentproto.HeaderNonce), Signature: r.Header.Get(agentproto.HeaderSignature), Body: body}
		if err = agentproto.Verify(r.Context(), request, credential, time.Now(), onlyNonce{}); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"desired_version":"9007199254740993","has_tasks":false}`))
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER, der}, PrivateKey: leafKey}}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()
	path := filepath.Join(t.TempDir(), "TEST-ONLY-ca.pem")
	if err = os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(der)
	cfg := config.Config{MasterURL: server.URL, CAFile: path, CASHA256: hex.EncodeToString(digest[:]), MainIP: "192.0.2.30", Root: "/TEST-ONLY/agent", OpenRestyBinary: "/TEST-ONLY/openresty"}
	h, err := NewHTTP(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer h.CloseIdleConnections()
	c := &Client{HTTP: h, BaseURL: server.URL, NodeID: 9007199254740993, Credential: credential, Now: time.Now}
	response, err := c.Heartbeat(t.Context(), &pb.HeartbeatRequest{AppliedVersion: 3})
	if err != nil {
		t.Fatal(err)
	}
	if response.DesiredVersion != 9007199254740993 {
		t.Fatal("bigint did not round-trip")
	}
	cfg.CASHA256 = strings.Repeat("0", 64)
	if _, err = NewHTTP(cfg); err == nil {
		t.Fatal("wrong CA fingerprint was accepted")
	}
	cfg.MasterURL = "http://127.0.0.1:" + strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port)
	cfg.InsecureDevelopmentHTTP = false
	if _, err = NewHTTP(cfg); err == nil {
		t.Fatal("implicit HTTP was accepted")
	}
}
func TestM302RemoteErrorsDoNotExposeBody(t *testing.T) {
	err := HTTPFailure(500, []byte(`{"reason":"AGENT_TEST_ONLY_PRIVATE_MATERIAL"}`))
	if strings.Contains(err.Error(), "PRIVATE_MATERIAL") {
		t.Fatal("unknown remote reason leaked")
	}
	failure := HTTPFailure(409, []byte(`{"reason":"AGENT_LEASE_LOST"}`))
	if !strings.Contains(failure.Error(), "LEASE_LOST") {
		t.Fatal("stable lease failure was lost")
	}
}
