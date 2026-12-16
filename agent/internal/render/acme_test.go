package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/pkg/configbundle"
)

// M6-06/R-CERT-03: site and default HTTP servers answer HTTP-01 challenges
// from the Agent's token directory, ahead of the site's request rules.
func TestRCERT03RenderACMEChallenge(t *testing.T) {
	b := m406Bundle(t)
	work := t.TempDir()
	edge := filepath.Join(work, "edge")
	r := Renderer{EdgeRoot: edge, RuntimeHome: filepath.Join(work, "runtime")}
	dir := filepath.Join(work, "out")
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	location := "location ^~ /.well-known/acme-challenge/ { content_by_lua_block { require('cdn.acme').serve() } }"
	for _, name := range []string{"conf/sites/5.conf", "conf/default-http.conf"} {
		if !strings.Contains(read(name), location) {
			t.Fatalf("%s lacks the ACME location", name)
		}
	}
	if !strings.Contains(read("conf/nginx.conf"), "map $host $cdn_acme_dir { default '/var/cache/cdn-go/acme'; }") {
		t.Fatal("nginx.conf lacks the ACME directory")
	}
}
