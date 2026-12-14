package configbundle

import (
	"encoding/json"
	"slices"
	"testing"
)

// M6-03 A3 / §9.9 HTTP/3: only sites that turn it on require the node's http3 capability.
func TestM603HTTP3Capability(t *testing.T) {
	b := l2TestBundle()
	site := l2TestSite()
	site.HTTPSPorts, site.CertificateID = []int{443}, "1"
	site.HTTPS = &HTTPSOptions{HTTP2: true}
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if slices.Contains(RequiredCapabilities(b), HTTP3Capability) {
		t.Fatal("HTTP/3 off must not require the capability")
	}
	site.HTTPS.HTTP3 = true
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if !slices.Contains(RequiredCapabilities(b), HTTP3Capability) {
		t.Fatal("HTTP/3 on must require the capability")
	}
}
