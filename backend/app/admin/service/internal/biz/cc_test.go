package biz

import (
	"encoding/json"
	"strings"
	"testing"
)

// R-CC-01: a matcher is an "and" of conditions; each field accepts only its own operators.
func TestM701MatcherConditionsAcceptDocumentedCombinations(t *testing.T) {
	got, err := ValidateCCConditions([]CCCondition{
		{Field: CCFieldIP, Op: CCOpInCIDR, Values: []string{"10.1.2.3/24", " 192.0.2.1 "}},
		{Field: CCFieldHeader, Key: " X-Token ", Op: CCOpExists},
		{Field: CCFieldCountry, Op: CCOpEq, Values: []string{"cn", "CN", "us"}},
		{Field: CCFieldASN, Op: CCOpNe, Values: []string{"as13335"}},
		{Field: CCField404Count, Op: CCOpGt, Values: []string{"30"}},
		{Field: CCFieldHTTPVersion, Op: CCOpEq, Values: []string{"http/2"}},
		{Field: CCFieldURIPath, Op: CCOpRegex, Values: []string{`^/api/v[0-9]+/`}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Values[0] != "10.1.2.0/24" || got[0].Values[1] != "192.0.2.1" {
		t.Fatalf("ip values not normalised: %#v", got[0].Values)
	}
	if got[1].Key != "x-token" || len(got[1].Values) != 0 {
		t.Fatalf("header condition: %#v", got[1])
	}
	if len(got[2].Values) != 2 || got[2].Values[0] != "CN" || got[2].Values[1] != "US" {
		t.Fatalf("country values: %#v", got[2].Values)
	}
	if got[3].Values[0] != "13335" || got[5].Values[0] != "HTTP/2.0" {
		t.Fatalf("asn/http version not normalised: %#v %#v", got[3], got[5])
	}
}

// R-CC-01: reject combinations that cannot be evaluated instead of storing them.
func TestM701MatcherConditionsRejectInvalid(t *testing.T) {
	cases := map[string][]CCCondition{
		"empty":                {},
		"unknown field":        {{Field: "cookie", Op: CCOpEq, Values: []string{"a"}}},
		"count with contains":  {{Field: CCField404Count, Op: CCOpContains, Values: []string{"1"}}},
		"count not a number":   {{Field: CCFieldUniqueUA, Op: CCOpGt, Values: []string{"many"}}},
		"count two values":     {{Field: CCFieldUniqueUA, Op: CCOpGt, Values: []string{"1", "2"}}},
		"ip with regex":        {{Field: CCFieldIP, Op: CCOpRegex, Values: []string{"1.*"}}},
		"bad cidr":             {{Field: CCFieldIP, Op: CCOpInCIDR, Values: []string{"10.0.0.0/33"}}},
		"header without key":   {{Field: CCFieldHeader, Op: CCOpEq, Values: []string{"a"}}},
		"key on non header":    {{Field: CCFieldHost, Key: "x", Op: CCOpEq, Values: []string{"a"}}},
		"exists with values":   {{Field: CCFieldHeader, Key: "x", Op: CCOpExists, Values: []string{"a"}}},
		"no values":            {{Field: CCFieldUA, Op: CCOpContains}},
		"bad regex":            {{Field: CCFieldUA, Op: CCOpRegex, Values: []string{"(unclosed"}}},
		"long regex":           {{Field: CCFieldUA, Op: CCOpRegex, Values: []string{strings.Repeat("a", CCMaxRegexRunes+1)}}},
		"country not 2 letter": {{Field: CCFieldCountry, Op: CCOpEq, Values: []string{"CHN"}}},
		"http version":         {{Field: CCFieldHTTPVersion, Op: CCOpEq, Values: []string{"HTTP/0.9"}}},
		"newline value":        {{Field: CCFieldUA, Op: CCOpEq, Values: []string{"a\nb"}}},
	}
	for name, c := range cases {
		if _, err := ValidateCCConditions(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	many := make([]CCCondition, CCMaxConditions+1)
	for i := range many {
		many[i] = CCCondition{Field: CCFieldHost, Op: CCOpEq, Values: []string{"a.example"}}
	}
	if _, err := ValidateCCConditions(many); err == nil {
		t.Error("too many conditions accepted")
	}
}

// R-CC-06, R-CC-07: geo and TLS fingerprint conditions name the node capability they need.
func TestM701RequiredCapabilities(t *testing.T) {
	got := CCRequiredCapabilities([]CCCondition{
		{Field: CCFieldCountry}, {Field: CCFieldCity}, {Field: CCFieldASN}, {Field: CCFieldUniqueTLSFP}, {Field: CCFieldHost},
	})
	want := []string{CCCapGeoASN, CCCapGeoRegion, CCCapTLSFP}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("capabilities %v, want %v", got, want)
	}
	if len(CCRequiredCapabilities([]CCCondition{{Field: CCFieldHost}})) != 0 {
		t.Fatal("plain conditions must not require capabilities")
	}
}

func filterJSON(t *testing.T, kind, raw string) (string, error) {
	t.Helper()
	out, err := ValidateCCFilter(kind, json.RawMessage(raw))
	return string(out), err
}

// §9.12: the eleven filter types each take their documented parameters only.
func TestM701FilterParams(t *testing.T) {
	good := map[string]string{
		CCFilterRate:        `{"window_seconds":10,"total_threshold":200,"url_threshold":60}`,
		CCFilterJS:          `{"window_seconds":60,"allowed_failures":3}`,
		CCFilterShield5:     `{"window_seconds":60,"allowed_failures":0}`,
		CCFilterClick:       `{"window_seconds":60,"allowed_failures":2}`,
		CCFilterClickSimple: `{"window_seconds":60,"allowed_failures":2}`,
		CCFilterSlide:       `{"window_seconds":60,"allowed_failures":2}`,
		CCFilterSlideSimple: `{"window_seconds":60,"allowed_failures":2}`,
		CCFilterCaptcha:     `{"window_seconds":60,"allowed_failures":2}`,
		CCFilterRotate:      `{"window_seconds":60,"allowed_failures":2}`,
		CCFilterRedirect302: `{"window_seconds":30,"allowed_failures":1}`,
		CCFilterURLAuth:     `{"mode":"A","max_skew_seconds":300,"window_seconds":60,"allowed_failures":5}`,
	}
	if len(good) != len(CCFilterTypes) {
		t.Fatalf("filter type table out of sync: %d vs %d", len(good), len(CCFilterTypes))
	}
	for kind, raw := range good {
		if _, err := filterJSON(t, kind, raw); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	bad := []struct{ kind, raw string }{
		{CCFilterRate, `{"window_seconds":10}`},
		{CCFilterRate, `{"window_seconds":0,"total_threshold":5}`},
		{CCFilterRate, `{"window_seconds":10,"total_threshold":5,"allowed_failures":1}`},
		{CCFilterJS, `{"window_seconds":60,"total_threshold":5}`},
		{CCFilterJS, `{"window_seconds":60,"allowed_failures":101}`},
		{CCFilterJS, `{"window_seconds":3601}`},
		{CCFilterJS, `{"window_seconds":60,"unknown":1}`},
		{CCFilterURLAuth, `{"mode":"C","max_skew_seconds":300,"window_seconds":60}`},
		{CCFilterURLAuth, `{"mode":"B","time_param":"t","max_skew_seconds":300,"window_seconds":60}`},
		{CCFilterURLAuth, `{"mode":"A","time_param":"sign","max_skew_seconds":300,"window_seconds":60}`},
		{CCFilterURLAuth, `{"mode":"A","sign_param":"bad name","max_skew_seconds":300,"window_seconds":60}`},
		{CCFilterURLAuth, `{"mode":"A","max_skew_seconds":0,"window_seconds":60}`},
		{CCFilterURLAuth, `{"mode":"A","secret":"x","max_skew_seconds":300,"window_seconds":60}`},
		{"NOPE", `{"window_seconds":60}`},
	}
	for _, c := range bad {
		if _, err := filterJSON(t, c.kind, c.raw); err == nil {
			t.Errorf("%s %s: accepted", c.kind, c.raw)
		}
	}
}

// §9.12 URL 鉴权: defaults for the signature and timestamp parameter names.
func TestM701URLAuthDefaultsParamNames(t *testing.T) {
	a, err := filterJSON(t, CCFilterURLAuth, `{"mode":"A","max_skew_seconds":300,"window_seconds":60}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a, `"sign_param":"sign"`) || !strings.Contains(a, `"time_param":"t"`) {
		t.Fatalf("mode A defaults: %s", a)
	}
	b, err := filterJSON(t, CCFilterURLAuth, `{"mode":"B","max_skew_seconds":300,"window_seconds":60}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b, "time_param") || !strings.Contains(b, `"sign_param":"sign"`) {
		t.Fatalf("mode B defaults: %s", b)
	}
}

// R-CC-01: a rule needs a matcher, filter 1, an action and a match mode; filter 2 differs from filter 1.
func TestM701RuleShape(t *testing.T) {
	ok := CCRuleItem{MatcherID: 1, Filter1ID: 2, Filter2ID: 3, Action: CCActionBlock, MatchMode: CCModeStop, Enabled: true}
	if err := ValidateCCRuleShape(ok); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*CCRuleItem){
		"no matcher":  func(r *CCRuleItem) { r.MatcherID = 0 },
		"no filter 1": func(r *CCRuleItem) { r.Filter1ID = 0 },
		"same filter": func(r *CCRuleItem) { r.Filter2ID = r.Filter1ID },
		"bad action":  func(r *CCRuleItem) { r.Action = "ALLOW" },
		"bad mode":    func(r *CCRuleItem) { r.MatchMode = "" },
	} {
		r := ok
		mutate(&r)
		if ValidateCCRuleShape(r) == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// §14: the related-object cap is the larger of the minimum and multiplier × sites.
func TestM701RelatedCap(t *testing.T) {
	if CCRelatedCap(10, 2, 3) != 10 || CCRelatedCap(10, 2, 30) != 60 || CCRelatedCap(0, 0, 99) != 0 {
		t.Fatal("unexpected caps")
	}
	if CCRelatedCap(10, 2, ^uint64(0)) != ^uint64(0) {
		t.Fatal("overflow must saturate")
	}
}

func TestM701NameRules(t *testing.T) {
	if n, err := ValidCCName("  宽松  "); err != nil || n != "宽松" {
		t.Fatalf("%q %v", n, err)
	}
	for _, bad := range []string{"", "   ", "a\nb", strings.Repeat("长", 65)} {
		if _, err := ValidCCName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// §9.12 URL 鉴权: the secret is plain visible ASCII of bounded length.
func TestM703SecretValidation(t *testing.T) {
	for _, good := range []string{"12345678", "test-only-secret", strings.Repeat("k", CCSecretMax), "Ab!#$%&()*+,-./:;<=>?@[]^_`{|}~"} {
		if err := ValidCCSecret(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{"", "short", strings.Repeat("k", CCSecretMax+1), "has space1", "tab\there12", "中文密钥中文密钥", "del\x7fchars12"} {
		if ValidCCSecret(bad) == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	if CCFilterSecretAAD(7) != "master:cc-filter:7:secret" {
		t.Fatal("the AAD is part of the key rotation inventory")
	}
}
