package configbundle

import (
	"strings"
	"testing"

	"cdn-go/pkg/l2policy"
)

// U-065/R-SITE-06: one request decision controls cache and CACHE_ONLY routing.
// The first matching rule wins even if a bypass makes it ineligible.
func TestM406CacheFirstRuleBypassesMethodsAndLocalHIT(t *testing.T) {
	request := CacheRequest{Method: "GET", Scheme: "http", Host: "a.test.invalid", Port: 8080, RawURI: "/asset.css?token=private&x=1", URI: "/asset.css", ClientIP: "192.0.2.9", Args: map[string][]string{"token": {"private"}}, Variables: map[string]string{"http_user_agent": "TEST ONLY probe"}}
	policy := CachePolicy{Rules: []CacheRule{{Scope: "SUFFIX", Value: ".css", TTLSeconds: 120, IgnoreQuery: true, Bypass: []CacheBypass{{Field: "ARG", Name: "token", Pattern: "^private$"}}}, {Scope: "ALL", TTLSeconds: 60, Bypass: []CacheBypass{}}}}
	decision, err := DecideCache(policy, request)
	if err != nil || decision.Eligible || decision.RuleIndex != 0 {
		t.Fatal("bypass fell through to later rule", decision, err)
	}
	use, err := UseL2("CACHE_ONLY", decision, true, false)
	if err != nil || use {
		t.Fatal("request cache bypass still routed to L2", err)
	}
	use, err = UseL2("GLOBAL", decision, true, false)
	if err != nil || !use {
		t.Fatal("GLOBAL ignored allowed proxy request", err)
	}
	request.Args = map[string][]string{}
	decision, err = DecideCache(policy, request)
	if err != nil || !decision.Eligible || strings.Contains(decision.CacheKey, "token") || !strings.Contains(decision.CacheKey, "a.test.invalid") {
		t.Fatal("wrong explicit cache eligibility/key", decision, err)
	}
	for _, mode := range []string{"CACHE_ONLY", "GLOBAL"} {
		use, err = UseL2(mode, decision, true, true)
		if err != nil || use {
			t.Fatal("local HIT proxied to L2", mode, err)
		}
		use, err = UseL2(mode, decision, false, false)
		if err != nil || use {
			t.Fatal("non-proxy request used L2", mode, err)
		}
	}
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "DELETE", "OPTIONS"} {
		request.Method = method
		got, err := DecideCache(policy, request)
		if err != nil || got.Eligible != (method == "GET" || method == "HEAD") {
			t.Fatal("wrong cache method decision", method, got, err)
		}
	}
	request.Method = "GET"
	original, err := l2policy.URLIdentity(request.Scheme, request.Host, request.Port, request.RawURI)
	if err != nil {
		t.Fatal(err)
	}
	request.RawURI = "/asset.css?token=other&x=1"
	changed, err := l2policy.URLIdentity(request.Scheme, request.Host, request.Port, request.RawURI)
	if err != nil || original == changed {
		t.Fatal("IgnoreQuery collapsed URL_HASH identity")
	}
	again, err := DecideCache(policy, request)
	if err != nil || again.CacheKey != decision.CacheKey {
		t.Fatal("IgnoreQuery failed for cache key", err)
	}
	request.Host = "b.test.invalid"
	again, err = DecideCache(policy, request)
	if err != nil || again.CacheKey == decision.CacheKey {
		t.Fatal("R-SITE-06 host absent from cache key", err)
	}
}

// M4-06/U-065: every supported request bypass is evaluated before proxy routing;
// nothing here tries to infer future response cacheability.
func TestM406RequestCacheScopesAndEveryBypass(t *testing.T) {
	request := CacheRequest{Method: "GET", Scheme: "https", Host: "a.test.invalid", Port: 8443, RawURI: "/assets/file.css?v=1", URI: "/assets/file.css", ClientIP: "192.0.2.9", Args: map[string][]string{"v": {"0", "1"}}, Variables: map[string]string{"http_user_agent": "TEST ONLY probe"}}
	for _, bypass := range []CacheBypass{
		{Field: "REQUEST_URI", Pattern: `[?]v=1$`},
		{Field: "URI", Pattern: `^/assets/file[.]css$`},
		{Field: "IP", Pattern: `^192[.]0[.]2[.]9$`},
		{Field: "PROTOCOL", Pattern: `^https$`},
		{Field: "HOST", Pattern: `^a[.]test[.]invalid$`},
		{Field: "ARG", Name: "v", Pattern: `^1$`},
		{Field: "VARIABLE", Name: "http_user_agent", Pattern: `probe$`},
	} {
		policy := CachePolicy{Rules: []CacheRule{{Scope: "ALL", TTLSeconds: 1, Bypass: []CacheBypass{bypass}}}}
		decision, err := DecideCache(policy, request)
		if err != nil || decision.Eligible || decision.RuleIndex != 0 {
			t.Fatal("bypass ignored", bypass.Field, err)
		}
	}
	for _, tc := range []struct {
		scope, value, uri string
		want              bool
	}{
		{"HOME", "", "/", true}, {"HOME", "", "/assets/file.css", false},
		{"DIRECTORY", "/assets/", "/assets/file.css", true}, {"DIRECTORY", "/assets/", "/assets2/file.css", false},
		{"SUFFIX", ".css", "/assets/file.css", true}, {"SUFFIX", ".css", "/assets/file.CSS", false},
		{"PATH", "/assets/file.css", "/assets/file.css", true}, {"PATH", "/assets/file.css", "/assets/other.css", false},
	} {
		policy := CachePolicy{Rules: []CacheRule{{Scope: tc.scope, Value: tc.value, TTLSeconds: 1, Bypass: []CacheBypass{}}}}
		request.URI = tc.uri
		got, err := DecideCache(policy, request)
		if err != nil || got.Eligible != tc.want {
			t.Fatal("wrong rule scope", tc.scope, tc.uri, got, err)
		}
	}
	for _, pattern := range []string{"", `(?=a)`, `(?i)a`, `\d+`, `\x41`, `[`, "a\n"} {
		if ValidateCachePattern(pattern) == nil {
			t.Fatal("nonportable pattern accepted", pattern)
		}
	}
	for _, pattern := range []string{`^/assets/.*[.]css$`, `a{1,3}`, `(GET|HEAD)`, `a\.css`} {
		if ValidateCachePattern(pattern) != nil {
			t.Fatal("portable pattern rejected", pattern)
		}
	}
	if matched, err := portableMatch("private$", "private\n"); err != nil || matched {
		t.Fatal("control-character bypass had engine-specific anchor behavior")
	}
	if matched, err := portableMatch(".*", string([]byte{255})); err != nil || matched {
		t.Fatal("invalid UTF-8 value had engine-specific matching behavior")
	}
	for _, bad := range []CachePolicy{
		{},
		{Rules: []CacheRule{{Scope: "ALL", TTLSeconds: 0, Bypass: []CacheBypass{}}}},
		{Rules: []CacheRule{{Scope: "DIRECTORY", Value: "/assets", TTLSeconds: 1, Bypass: []CacheBypass{}}}},
		{Rules: []CacheRule{{Scope: "ALL", TTLSeconds: 1, Bypass: []CacheBypass{{Field: "VARIABLE", Name: "arbitrary_nginx_variable", Pattern: "x"}}}}},
		{Rules: []CacheRule{{Scope: "ALL", TTLSeconds: 1, Bypass: []CacheBypass{{Field: "ARG", Name: "", Pattern: "x"}}}}},
	} {
		if bad.Validate() == nil {
			t.Fatal("invalid cache contract accepted")
		}
	}
	if _, err := UseL2("UNKNOWN", CacheDecision{}, true, false); err == nil {
		t.Fatal("unknown mode accepted")
	}
}
