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
	raw, err := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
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
