package render

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// R-CC-02 / M7-04: the ClientHello phase exists only when the firewall settings ask for a handshake limit.
func TestTLSHandshakeGuardIsRenderedOnlyWhenConfigured(t *testing.T) {
	base := firewallsetting.CC{Enabled: true, BanSeconds: 360, WhitelistSeconds: 21600, BlockMode: "PAGE", Whitelist: []string{}, Blacklist: []string{}}
	for name, cc := range map[string]*firewallsetting.CC{"none": nil, "off": &base} {
		if out := renderedWithFirewall(t, cc); strings.Contains(out, "ssl_client_hello_by_lua_block") || strings.Contains(out, "cdn_tls") {
			t.Fatalf("%s: the handshake guard must not be rendered", name)
		}
	}
	limited := base
	limited.TLSHandshakeLimit = 50
	out := renderedWithFirewall(t, &limited)
	for _, want := range []string{"lua_shared_dict cdn_tls 10m;", "ssl_client_hello_by_lua_block { require('cdn.tls_guard').hello() }"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q", want)
		}
	}
	limited.Enabled = false
	if out = renderedWithFirewall(t, &limited); strings.Contains(out, "ssl_client_hello_by_lua_block") {
		t.Fatal("the master switch turns the guard off")
	}
}

func TestFirewallControlLocationIsRendered(t *testing.T) { // M7-04
	if out := renderedWithFirewall(t, nil); !strings.Contains(out, "location = /firewall") {
		t.Fatal("the Agent's firewall control is missing")
	}
}
