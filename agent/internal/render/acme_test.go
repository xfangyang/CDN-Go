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
	if !strings.Contains(read("conf/nginx.conf"), "map $host $cdn_acme_dir { default '/var/cache/cdn-go-data/acme'; }") {
		t.Fatal("nginx.conf lacks the ACME directory")
	}
}

// M7-02: the CC counters live in a shared dictionary and the image challenges the Agent
// prepares are read from the cache directory, like the ACME tokens.
func TestM702RenderCCDictionaryAndPoolDirectory(t *testing.T) {
	b := m406Bundle(t)
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	dir := filepath.Join(work, "out")
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"lua_shared_dict cdn_cc 20m;", "map $host $cdn_cc_dir { default '/var/cache/cdn-go-data/cc'; }"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("nginx.conf lacks %q", want)
		}
	}
}
