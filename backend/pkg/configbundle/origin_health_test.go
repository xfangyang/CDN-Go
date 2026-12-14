package configbundle

import (
	"encoding/json"
	"slices"
	"testing"
)

// M6-03 A3 / §9.9 健康检查: the probe is strictly typed and capability gated.
func TestM603OriginHealthCheck(t *testing.T) {
	ok := []OriginHealthCheck{
		{Path: "/", Statuses: []int{200}},
		{Host: "health.test.invalid", Path: "/status?full=1", Statuses: []int{200, 204, 301}},
	}
	for i, h := range ok {
		if h.Validate() != nil {
			t.Fatal("valid check rejected", i)
		}
	}
	bad := []OriginHealthCheck{
		{Path: "", Statuses: []int{200}},
		{Path: "status", Statuses: []int{200}},
		{Path: "/a b", Statuses: []int{200}},
		{Path: "/\r\nX: y", Statuses: []int{200}},
		{Path: "/", Statuses: nil},
		{Path: "/", Statuses: []int{99}},
		{Path: "/", Statuses: []int{200, 200}},
		{Host: "Bad Host", Path: "/", Statuses: []int{200}},
	}
	for i, h := range bad {
		if h.Validate() == nil {
			t.Fatal("invalid check accepted", i)
		}
	}
	b := l2TestBundle()
	site := l2TestSite()
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if slices.Contains(RequiredCapabilities(b), OriginHealthCapability) {
		t.Fatal("no health check must not require the capability")
	}
	site.Origin.HealthCheck = &ok[1]
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if !slices.Contains(RequiredCapabilities(b), OriginHealthCapability) || site.Origin.Validate() != nil {
		t.Fatal("health check must require the capability")
	}
	site.Origin.HealthCheck = &bad[0]
	if site.Origin.Validate() == nil {
		t.Fatal("origin must validate its health check")
	}
}
