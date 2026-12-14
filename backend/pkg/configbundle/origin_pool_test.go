package configbundle

import (
	"encoding/json"
	"slices"
	"testing"
)

// M6-slice S4 / §9.9: the origin pool is strictly typed and capability gated.
func TestS4OriginPoolValidationAndCapability(t *testing.T) {
	pool := func(method string, servers ...OriginServer) OriginPolicy {
		o := l2TestSite().Origin
		o.Servers, o.LoadMethod = servers, method
		return o
	}
	ok := []OriginPolicy{
		l2TestSite().Origin, // M4 single address stays valid
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.20", Weight: 3}, OriginServer{Address: "192.0.2.21", Weight: 1},
			OriginServer{Address: "192.0.2.22", Weight: 1, Backup: true}),
		pool("IP_HASH", OriginServer{Address: "192.0.2.20", Weight: 1}, OriginServer{Address: "192.0.2.21", Weight: 1}),
	}
	domain := l2TestSite().Origin
	domain.Address = "origin.test.invalid"
	domain.Servers, domain.LoadMethod = []OriginServer{{Address: "origin.test.invalid", Weight: 1}}, "ROUND_ROBIN"
	ok = append(ok, domain)
	for i, o := range ok {
		if o.Validate() != nil {
			t.Fatal("valid origin rejected", i)
		}
	}
	bad := []OriginPolicy{
		pool("ROUND_ROBIN"), // method without servers
		pool("", OriginServer{Address: "192.0.2.20", Weight: 1}),
		pool("FASTEST", OriginServer{Address: "192.0.2.20", Weight: 1}),
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.20", Weight: 0}),
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.20", Weight: 101}),
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.20", Weight: 1}, OriginServer{Address: "192.0.2.20", Weight: 1}),
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.20", Weight: 1, Backup: true}),                                             // no primary
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.21", Weight: 1}),                                                           // Address is not the primary
		pool("IP_HASH", OriginServer{Address: "192.0.2.20", Weight: 1}, OriginServer{Address: "192.0.2.21", Weight: 1, Backup: true}), // ip_hash has no backup
		pool("ROUND_ROBIN", OriginServer{Address: "192.0.2.20", Weight: 1}, OriginServer{Address: "origin.test.invalid", Weight: 1}),  // mixed
	}
	for i, o := range bad {
		if o.Validate() == nil {
			t.Fatal("invalid origin accepted", i)
		}
	}

	b := l2TestBundle()
	site := l2TestSite()
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if slices.Contains(RequiredCapabilities(b), OriginPoolCapability) {
		t.Fatal("single-address site must not require the pool capability")
	}
	site.Origin = ok[1]
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if !slices.Contains(RequiredCapabilities(b), OriginPoolCapability) || !site.UsesOriginPool() {
		t.Fatal("pool site must require the pool capability")
	}
	if CheckCapabilities(L2SchemaVersion, RequiredCapabilities(b), []string{L2Capability}, []uint32{1, 2}) == nil {
		t.Fatal("agent without the pool capability accepted")
	}
}
