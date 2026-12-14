package configbundle

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func r2Advanced() AdvancedOptions {
	return AdvancedOptions{WebSocket: true,
		Hotlink:         &HotlinkPolicy{Mode: "ALLOW", Domains: []string{"a.test.invalid", "*.b.test.invalid"}, AllowEmpty: true},
		Redirects:       []RedirectRule{{Host: "old.test.invalid:8080", Pattern: "^/old/", Target: "https://new.test.invalid", Code: 301, KeepPath: true}},
		RequestHeaders:  []HeaderRule{{Name: "X-Real-IP", Value: "$client_ip"}},
		ResponseHeaders: []HeaderRule{{Name: "X-Served-By", Value: "cdn-go"}},
		ErrorPages:      []ErrorPage{{Code: "404", HTML: "<h1>TEST ONLY</h1>"}, {Code: "50x", HTML: "<h1>down</h1>"}},
	}
}

// M6-03 R2 / §9.9 高级设置: the node contract rejects anything Nginx or Lua could misread.
func TestM603AdvancedOptionsValidation(t *testing.T) {
	if err := r2Advanced().Validate(); err != nil {
		t.Fatal("valid advanced options rejected", err)
	}
	empty := AdvancedOptions{Redirects: []RedirectRule{}, RequestHeaders: []HeaderRule{}, ResponseHeaders: []HeaderRule{}, ErrorPages: []ErrorPage{}}
	if err := empty.Validate(); err != nil {
		t.Fatal("empty advanced options rejected", err)
	}
	bad := []func(*AdvancedOptions){
		func(a *AdvancedOptions) { a.Redirects = nil },
		func(a *AdvancedOptions) { a.Redirects[0].Code = 307 },
		func(a *AdvancedOptions) { a.Redirects[0].Pattern = "(" },
		func(a *AdvancedOptions) { a.Redirects[0].Target = "/relative" },
		func(a *AdvancedOptions) { a.Redirects[0].Target = "https://u:p@x.test.invalid" },
		func(a *AdvancedOptions) { a.Redirects[0].Target = "javascript:alert(1)" },
		func(a *AdvancedOptions) { a.Redirects[0].Host = "a.test.invalid:0" },
		func(a *AdvancedOptions) { a.Redirects[0].Host = "*.a.test.invalid" },
		func(a *AdvancedOptions) { a.RequestHeaders[0].Name = "Host" },
		func(a *AdvancedOptions) { a.RequestHeaders[0].Name = "X-CDN-L1" },
		func(a *AdvancedOptions) { a.RequestHeaders[0].Name = "Bad Name" },
		func(a *AdvancedOptions) { a.RequestHeaders[0].Value = "$http_cookie" },
		func(a *AdvancedOptions) { a.RequestHeaders[0].Value = "a\r\nb" },
		func(a *AdvancedOptions) { a.RequestHeaders = append(a.RequestHeaders, HeaderRule{Name: "x-real-ip", Value: "1"}) },
		func(a *AdvancedOptions) { a.ResponseHeaders[0].Value = "$host" },
		func(a *AdvancedOptions) { a.Hotlink.Mode = "MAYBE" },
		func(a *AdvancedOptions) { a.Hotlink.Domains = []string{"A.test"} },
		func(a *AdvancedOptions) { a.Hotlink.Domains = nil },
		func(a *AdvancedOptions) { a.ErrorPages[0].Code = "403" },
		func(a *AdvancedOptions) { a.ErrorPages[1].Code = "404" },
		func(a *AdvancedOptions) { a.ErrorPages[0].HTML = strings.Repeat("x", MaxSiteErrorPage+1) },
	}
	for i, mutate := range bad {
		a := r2Advanced()
		a.Hotlink = &HotlinkPolicy{Mode: "ALLOW", Domains: []string{"a.test.invalid"}}
		mutate(&a)
		if a.Validate() == nil {
			t.Fatal("invalid advanced options accepted", i)
		}
	}
	if !slices.Equal(ErrorPageCodes("50x"), []int{500, 502, 503, 504}) || !slices.Equal(ErrorPageCodes("404"), []int{404}) {
		t.Fatal("error page codes")
	}
}

func TestM603AdvancedCapability(t *testing.T) {
	site := l2TestSite()
	b := l2TestBundle()
	raw, _ := json.Marshal(site)
	b.Sites = []json.RawMessage{raw}
	if slices.Contains(RequiredCapabilities(b), SiteAdvancedCapability) {
		t.Fatal("plain site must not require the advanced capability")
	}
	a := r2Advanced()
	site.Advanced = &a
	raw, _ = json.Marshal(site)
	b.Sites = []json.RawMessage{raw}
	if !slices.Contains(RequiredCapabilities(b), SiteAdvancedCapability) {
		t.Fatal("advanced site must require the capability")
	}
	if _, err := ParseV2Site(raw); err != nil {
		t.Fatal("advanced site rejected", err)
	}
	a.Redirects = nil
	raw, _ = json.Marshal(site)
	if _, err := ParseV2Site(raw); err == nil {
		t.Fatal("invalid advanced site accepted")
	}
}
