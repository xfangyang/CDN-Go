package client

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/monitor/internal/config"
)

// M4-05/§10.12: pinned master CA, ordinary chain/hostname checks and no redirects/error-body leakage.
func TestM405PrivateMasterTLSAndBoundedErrors(t *testing.T) {
	public, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "FAKE M405 TEST ONLY CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, e := x509.CreateCertificate(rand.Reader, ca, ca, public, key)
	if e != nil {
		t.Fatal(e)
	}
	server := &x509.Certificate{SerialNumber: big.NewInt(2), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	serverDER, e := x509.CreateCertificate(rand.Reader, server, ca, public, key)
	if e != nil {
		t.Fatal(e)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/monitor/v1/targets" {
			http.Redirect(w, r, "/agent/v1/targets", http.StatusFound)
			return
		}
		w.WriteHeader(401)
		_, _ = w.Write([]byte("FAKE_SECRET_MUST_NOT_BE_LOGGED"))
	}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{serverDER, caDER}, PrivateKey: key}}}
	s.StartTLS()
	defer s.Close()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	caFile := filepath.Join(root, "ca.pem")
	if e = os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0600); e != nil {
		t.Fatal(e)
	}
	hash := sha256.Sum256(caDER)
	cfg := config.Config{MasterURL: s.URL, Root: filepath.Join(root, "monitor"), CAFile: caFile, CASHA256: hex.EncodeToString(hash[:]), HeartbeatIntervalSeconds: 10, PollIntervalSeconds: 2, RequestTimeoutMS: 500, Concurrency: 1}
	h, e := NewHTTP(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer h.CloseIdleConnections()
	c := &Client{HTTP: h, BaseURL: s.URL, PointID: 7, Credential: []byte(strings.Repeat("F", 32)), Now: time.Now}
	if e = c.SetRuntime(cfg.Runtime()); e != nil {
		t.Fatal(e)
	}
	if _, e = c.Targets(t.Context()); e == nil {
		t.Fatal("redirect accepted")
	}
	if _, e = c.Heartbeat(t.Context(), &pb.HeartbeatRequest{}); e == nil || strings.Contains(e.Error(), "FAKE_SECRET") {
		t.Fatal(e)
	}
	cfg.CASHA256 = strings.Repeat("0", 64)
	if _, e = NewHTTP(cfg); e == nil {
		t.Fatal("wrong fingerprint accepted")
	}
	if e = os.Chmod(caFile, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = NewHTTP(cfg); e == nil {
		t.Fatal("public/unowned trust file accepted")
	}
}
