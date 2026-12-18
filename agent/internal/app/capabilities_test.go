package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"cdn-go/pkg/configbundle"
)

// M6-03 A3: HTTP/3 is advertised only by an OpenResty built with QUIC.
func TestM603HTTP3Capability(t *testing.T) {
	if !hasHTTP3([]byte("configure arguments: --with-http_ssl_module --with-http_v3_module")) || hasHTTP3([]byte("configure arguments: --with-http_v2_module")) {
		t.Fatal("http_v3_module detection")
	}
	if slices.Contains(siteCapabilities(false, "config.apply.v1"), configbundle.HTTP3Capability) {
		t.Fatal("no QUIC build, no http3")
	}
	caps := siteCapabilities(true, "config.apply.v1")
	if !slices.Contains(caps, configbundle.HTTP3Capability) || caps[0] != "config.apply.v1" || !slices.Contains(caps, configbundle.OriginHealthCapability) {
		t.Fatal("capabilities", caps)
	}
}

// M7-10: every Agent runs the WAF; the SQL injection and XSS checks also need libinjection in the runtime.
func TestM710WAFCapabilities(t *testing.T) {
	libinjectionReady.Store(false)
	caps := siteCapabilities(false, "config.apply.v1")
	if !slices.Contains(caps, configbundle.WAFCapability) || slices.Contains(caps, configbundle.WAFLibinjectionCapability) {
		t.Fatal("WAF without libinjection", caps)
	}
	libinjectionReady.Store(true)
	defer libinjectionReady.Store(false)
	if !slices.Contains(siteCapabilities(false), configbundle.WAFLibinjectionCapability) {
		t.Fatal("libinjection is reported once the runtime has it")
	}
	home := t.TempDir()
	binary := filepath.Join(home, "nginx", "sbin", "openresty")
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if hasLibinjection(binary) {
		t.Fatal("no library yet")
	}
	if err := os.MkdirAll(filepath.Join(home, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "lib", "libinjection.so.4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasLibinjection(binary) || hasLibinjection(filepath.Join(home, "missing")) {
		t.Fatal("library detection")
	}
}
