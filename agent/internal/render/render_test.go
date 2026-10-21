package render

import (
	"bytes"
	"cdn-go/pkg/configbundle"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// M3-04 / U-042: exact minimum listeners and defaults, closed future domains and private outputs.
func TestM304MinimumRenderingAndInjectionGuards(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, "rendered")
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "openresty")}
	b := configbundle.Empty(configbundle.Node{ID: "1", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	m := configbundle.Metadata{NodeID: 1, Version: 1, Schema: 1, SHA256: strings.Repeat("a", 64)}
	p, err := r.Render(dir, b, m)
	if err != nil {
		t.Fatal(err)
	}
	if p.HTTP != "127.0.0.1:80" || p.HTTPS != "127.0.0.1:443" {
		t.Fatal("empty node listener defaults changed", p)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"worker_processes auto;", "worker_rlimit_nofile 65536;", "worker_shutdown_timeout 30s;", "worker_connections 4096;", "lua_shared_dict cdn_policy 16777216;", dir + "/policy/config.json"} {
		if !strings.Contains(string(raw), want) {
			t.Fatal("missing confirmed minimum directive", want)
		}
	}
	if strings.Count(string(raw), r.RuntimeHome+"/lualib/?.lua") != 2 || strings.Count(string(raw), r.RuntimeHome+"/lualib/?.so") != 2 {
		t.Fatal("HTTP and Stream must both resolve the relocated runtime libraries")
	}
	for _, part := range []string{"sites", "streams", "certs"} {
		items, err := os.ReadDir(filepath.Join(dir, "conf", part))
		if err != nil || len(items) != 0 {
			t.Fatal("empty production bundle emitted fake business data", part, err)
		}
	}
	for _, bad := range []string{"/tmp/bad';user root;", "/tmp/../bad", "/"} {
		r.EdgeRoot = bad
		if _, err = r.Render(dir, b, m); err == nil {
			t.Fatal("path injection accepted")
		}
	}
	r.EdgeRoot = filepath.Join(work, "edge")
	m.SHA256 = "';error('TEST ONLY')"
	if _, err = r.Render(dir, b, m); err == nil {
		t.Fatal("untrusted digest entered Lua")
	}
	m.SHA256 = strings.Repeat("a", 64)
	r.HTTPListen = "0.0.0.0:80; return 200"
	if _, err = r.Render(dir, b, m); err == nil {
		t.Fatal("listener injection accepted")
	}
}
