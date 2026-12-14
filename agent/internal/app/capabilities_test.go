package app

import (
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
