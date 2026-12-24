package configbundle

import (
	"encoding/json"
	"slices"
	"testing"
)

// R-SITE-06 分片回源：只有开了分片的网站才要求节点认识这个开关；没开时配置与旧版一致。
func TestSliceCapability(t *testing.T) {
	b := l2TestBundle()
	site := l2TestSite()
	site.Cache.Rules = []CacheRule{{Scope: "ALL", TTLSeconds: 60, Bypass: []CacheBypass{}}}
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if slices.Contains(RequiredCapabilities(b), SliceCapability) {
		t.Fatal("slice off must not require the capability")
	}
	site.Cache.Rules[0].Slice = true
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if !slices.Contains(RequiredCapabilities(b), SliceCapability) {
		t.Fatal("slice on must require the capability")
	}
}
