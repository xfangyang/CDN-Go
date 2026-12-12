package configbundle

import (
	"encoding/json"
	"slices"
	"testing"
)

// M6-slice S6: HTTPS options need HTTPS ports and are capability gated.
func TestS6HTTPSOptionsValidation(t *testing.T) {
	site := l2TestSite()
	site.L2ConfigID, site.HTTPPorts, site.HTTPSPorts, site.CertificateID = "", []int{80}, []int{443, 8443}, "1"
	for _, ok := range []HTTPSOptions{{HTTP2: true}, {ForceHTTPS: true, RedirectPort: 8443, HSTS: true}} {
		site.HTTPS = &ok
		if site.validateHTTPS() != nil {
			t.Fatal("valid HTTPS options rejected", ok)
		}
	}
	for _, bad := range []HTTPSOptions{{ForceHTTPS: true, RedirectPort: 9443}, {RedirectPort: 443}} {
		site.HTTPS = &bad
		if site.validateHTTPS() == nil {
			t.Fatal("invalid HTTPS options accepted", bad)
		}
	}
	site.HTTPS = &HTTPSOptions{ForceHTTPS: true, RedirectPort: 443}
	plain := site
	plain.HTTPPorts = []int{}
	if plain.validateHTTPS() == nil {
		t.Fatal("force HTTPS without an HTTP listener accepted")
	}
	plain = site
	plain.HTTPSPorts = []int{}
	if plain.validateHTTPS() == nil {
		t.Fatal("HTTPS options without HTTPS ports accepted")
	}
	b := l2TestBundle()
	raw, _ := json.Marshal(site)
	b.Sites = []json.RawMessage{raw}
	if !slices.Contains(RequiredCapabilities(b), SiteHTTPSCapability) {
		t.Fatal("HTTPS site must require the capability")
	}
}
