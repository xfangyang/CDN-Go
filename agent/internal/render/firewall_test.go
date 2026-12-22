package render

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"
)

func renderedWithFirewall(t *testing.T, cc *firewallsetting.CC) string {
	t.Helper()
	work := t.TempDir()
	dir := filepath.Join(work, "rendered")
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "openresty")}
	b := configbundle.Empty(configbundle.Node{ID: "1", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	if cc != nil {
		raw, err := json.Marshal(cc)
		if err != nil {
			t.Fatal(err)
		}
		b.Firewall = map[string]json.RawMessage{"cc": raw}
	}
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 1, Version: 1, Schema: 1, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, name := range []string{"conf/nginx.conf", "conf/default-https.conf"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		all.Write(raw)
	}
	return all.String()
}

// R-CC-02 / M7-04: OpenResty refuses ssl_client_hello_by_lua_block at http level ("no ssl configured for the server"
// on the port-80 servers), so the directive must sit in the 443 default server and nowhere else.
func TestTLSHandshakeGuardDirectiveIsOnlyInTheSSLServer(t *testing.T) {
	limited := firewallsetting.CC{Enabled: true, BanSeconds: 360, WhitelistSeconds: 21600, BlockMode: "PAGE", Whitelist: []string{}, Blacklist: []string{}, TLSHandshakeLimit: 50}
	work := t.TempDir()
	dir := filepath.Join(work, "rendered")
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "openresty")}
	b := configbundle.Empty(configbundle.Node{ID: "1", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	raw, _ := json.Marshal(&limited)
	b.Firewall = map[string]json.RawMessage{"cc": raw}
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 1, Version: 1, Schema: 1, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	main, _ := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	https, _ := os.ReadFile(filepath.Join(dir, "conf/default-https.conf"))
	plain, _ := os.ReadFile(filepath.Join(dir, "conf/default-http.conf"))
	if strings.Contains(string(main), "ssl_client_hello_by_lua_block") || strings.Contains(string(plain), "ssl_client_hello_by_lua_block") {
		t.Fatal("the directive must not be inherited by servers without an ssl listener")
	}
	if !strings.Contains(string(https), "ssl_client_hello_by_lua_block") || !strings.Contains(string(https), "ssl default_server") {
		t.Fatal("the 443 default server must carry the handshake guard")
	}
}

// R-CC-02 / M7-04 / M8: the ClientHello phase always records the fingerprint; the handshake limit runs in it
// only when the firewall settings ask for one.
func TestTLSHandshakeGuardIsRenderedOnlyWhenConfigured(t *testing.T) {
	base := firewallsetting.CC{Enabled: true, BanSeconds: 360, WhitelistSeconds: 21600, BlockMode: "PAGE", Whitelist: []string{}, Blacklist: []string{}}
	for name, cc := range map[string]*firewallsetting.CC{"none": nil, "off": &base} {
		out := renderedWithFirewall(t, cc)
		if strings.Contains(out, "hello(true)") || strings.Contains(out, "lua_shared_dict cdn_tls") {
			t.Fatalf("%s: the handshake limit must not be rendered", name)
		}
		if !strings.Contains(out, "require('cdn.tls_hello').hello(false)") {
			t.Fatalf("%s: the fingerprint is not recorded", name)
		}
	}
	limited := base
	limited.TLSHandshakeLimit = 50
	out := renderedWithFirewall(t, &limited)
	for _, want := range []string{"lua_shared_dict cdn_tls 10m;", "ssl_client_hello_by_lua_block { require('cdn.tls_hello').hello(true) }"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q", want)
		}
	}
	limited.Enabled = false
	if out = renderedWithFirewall(t, &limited); strings.Contains(out, "hello(true)") {
		t.Fatal("the master switch turns the guard off")
	}
}

func TestFirewallControlLocationIsRendered(t *testing.T) { // M7-04
	if out := renderedWithFirewall(t, nil); !strings.Contains(out, "location = /firewall") {
		t.Fatal("the Agent's firewall control is missing")
	}
}

// R-CC-02 / M7-04 (real machine, OpenResty 1.31): the ClientHello callback of the server chosen by SNI runs for the
// handshake, and a handshake whose server has none is dropped ("no ssl_client_hello_by_lua* defined in server").
// So every server with an ssl listener carries the directive; a port-80-only site must not ("no ssl configured").
func TestTLSHandshakeGuardIsInEveryServerWithSSL(t *testing.T) {
	b := m406Bundle(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M704"},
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
	site.HTTPSPorts, site.CertificateID = []int{443}, "1"
	secure, err := json.Marshal(site)
	if err != nil {
		t.Fatal(err)
	}
	plain := site
	plain.ID, plain.Hosts, plain.HTTPSPorts, plain.CertificateID = "6", []string{"plain.test.invalid"}, []int{}, ""
	plainRaw, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(&firewallsetting.CC{Enabled: true, BanSeconds: 360, WhitelistSeconds: 21600, BlockMode: "PAGE", Whitelist: []string{}, Blacklist: []string{}, TLSHandshakeLimit: 50})
	b.Firewall = map[string]json.RawMessage{"cc": raw}
	b.Certificates, b.Sites = []json.RawMessage{cert}, []json.RawMessage{secure, plainRaw}
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	dir := filepath.Join(work, "generation")
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	withSSL, _ := os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
	withoutSSL, _ := os.ReadFile(filepath.Join(dir, "conf/sites/6.conf"))
	if !strings.Contains(string(withSSL), "ssl_client_hello_by_lua_block") {
		t.Fatal("a site with an ssl listener needs the handshake guard")
	}
	if strings.Contains(string(withoutSSL), "ssl_client_hello_by_lua_block") {
		t.Fatal("a site without an ssl listener must not carry it")
	}
}
