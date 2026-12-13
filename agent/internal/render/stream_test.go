package render

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/pkg/configbundle"
)

// M6-09 / R-STREAM-01, §9.15: a rule renders one upstream with weights and the
// chosen balance, TCP and UDP servers, PROXY protocol on TCP only, ACL lines
// in order and the per-IP connection limit.
func TestM609RenderStream(t *testing.T) {
	b := m406Bundle(t)
	s := configbundle.StreamRuntimePolicy{
		StreamPolicy: configbundle.StreamPolicy{ID: "11", UserID: "1", UserPackageID: "1", Disabled: false,
			Listens: []configbundle.StreamListen{{Port: 9000, Protocol: "TCP"}, {Port: 9001, Protocol: "UDP"}}},
		Origins: []configbundle.StreamOrigin{{IP: "192.0.2.20", Port: 8080, Weight: 3}, {IP: "192.0.2.21", Port: 8080, Weight: 1}},
		Balance: "HASH_CLIENT_IP", ProxyProtocol: true, ConnLimitPerIP: 7,
		ACL: []configbundle.StreamACLRule{{CIDR: "198.51.100.0/24", Action: "DENY"}, {CIDR: "203.0.113.9", Action: "ALLOW"}},
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	b.Streams = []json.RawMessage{raw}
	work := t.TempDir()
	dir := filepath.Join(work, "config")
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	if _, err = r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(dir, "conf/streams/11.conf"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{
		"upstream cdn_stream_11 {", "hash $remote_addr consistent;",
		"server 192.0.2.20:8080 weight=3;", "server 192.0.2.21:8080 weight=1;",
		"listen 0.0.0.0:9000;", "listen 0.0.0.0:9001 udp;",
		"deny 198.51.100.0/24;\n    allow 203.0.113.9;", "limit_conn cdn_stream_ip 7;",
		"include '" + dir + "/conf/hooks/stream-preread.conf';", "proxy_pass cdn_stream_11;",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Count(text, "server {") != 2 || strings.Count(text, "proxy_protocol on;") != 1 ||
		strings.Index(text, "proxy_protocol on;") > strings.Index(text, "udp;") {
		t.Fatalf("PROXY protocol must be on the TCP server only:\n%s", text)
	}
	main, err := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(main), "limit_conn_zone $binary_remote_addr$protocol$server_port zone=cdn_stream_ip:10m;") {
		t.Fatal("stream connection zone missing")
	}

	// A stream on an L2 node or on a site's TCP port is refused before rendering.
	site := b
	site.Streams = []json.RawMessage{[]byte(strings.Replace(string(raw), `"port":9000`, `"port":8080`, 1))}
	if site.Validate() == nil {
		t.Fatal("TCP stream on a site port must be refused")
	}
}
