package render

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/configbundle"
)

// M6-slice S6 / §9.9 HTTPS: force HTTPS, HSTS and HTTP/2 render into the site server.
func TestS6RenderHTTPSOptions(t *testing.T) {
	b := m406Bundle(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY S6"},
		DNSNames: []string{"site.test.invalid"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := json.Marshal(configbundle.CertificatePolicy{ID: "1", CertificatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))})
	if err != nil {
		t.Fatal(err)
	}
	site, err := configbundle.ParseV2Site(b.Sites[0])
	if err != nil {
		t.Fatal(err)
	}
	site.L2ConfigID, site.Origin.Protocol = "", "HTTP"
	site.HTTPSPorts, site.CertificateID = []int{443, 8443}, "1"
	site.HTTPS = &configbundle.HTTPSOptions{ForceHTTPS: true, RedirectPort: 8443, HSTS: true, HTTP2: true, HTTP3: true,
		SSLProtocols: []string{"TLSv1.1", "TLSv1.2", "TLSv1.3"}, SSLCiphers: "DEFAULT:@SECLEVEL=0", OCSPStapling: true}
	raw, err := json.Marshal(site)
	if err != nil {
		t.Fatal(err)
	}
	// M6-03 A3: a second HTTP/3 site on the same ports must not repeat reuseport.
	other := site
	other.ID, other.Hosts = "6", []string{"other.test.invalid"}
	otherRaw, err := json.Marshal(other)
	if err != nil {
		t.Fatal(err)
	}
	b.Certificates, b.Sites = []json.RawMessage{cert}, []json.RawMessage{raw, otherRaw}
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	dir := filepath.Join(work, "generation")
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"http2 on;", "return 301 https://$host:8443$request_uri;",
		`set $cdn_hsts "max-age=31536000";`, "add_header Strict-Transport-Security $cdn_hsts always;",
		"listen 0.0.0.0:443 quic reuseport;", "listen 0.0.0.0:8443 quic reuseport;", "http3 on;",
		`add_header Alt-Svc 'h3=":$server_port"; ma=86400' always;`,
		"ssl_protocols TLSv1.1 TLSv1.2 TLSv1.3;", "ssl_ciphers 'DEFAULT:@SECLEVEL=0';", "ssl_stapling on;"} {
		if !strings.Contains(string(conf), want) {
			t.Fatal("missing HTTPS directive", want, string(conf))
		}
	}
	second, err := os.ReadFile(filepath.Join(dir, "conf/sites/6.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(second), "listen 0.0.0.0:443 quic;") || strings.Contains(string(second), "reuseport") {
		t.Fatal("reuseport must appear once per address", string(second))
	}

	// 443 is omitted from the redirect; options off render nothing.
	site.HTTPS = &configbundle.HTTPSOptions{ForceHTTPS: true, RedirectPort: 443}
	raw, _ = json.Marshal(site)
	b.Sites = []json.RawMessage{raw}
	if _, err := r.Render(filepath.Join(work, "second"), b, configbundle.Metadata{NodeID: 7, Version: 2, Schema: 2, SHA256: strings.Repeat("b", 64)}); err != nil {
		t.Fatal(err)
	}
	conf, err = os.ReadFile(filepath.Join(work, "second", "conf/sites/5.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), "return 301 https://$host$request_uri;") || strings.Contains(string(conf), "http2 on;") || strings.Contains(string(conf), "Strict-Transport-Security") || strings.Contains(string(conf), "quic") ||
		!strings.Contains(string(conf), "ssl_protocols TLSv1.2 TLSv1.3;") || strings.Contains(string(conf), "ssl_stapling") {
		t.Fatal("443 redirect or disabled options", string(conf))
	}
}
