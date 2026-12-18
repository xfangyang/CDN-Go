package configbundle

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"cdn-go/pkg/firewallsetting"
	"cdn-go/pkg/wafcore"
)

func okCondition() Condition {
	return Condition{Field: "ip", Op: "in_cidr", Values: []string{"203.0.113.0/24"}}
}

func okCC() CCPolicy {
	return CCPolicy{
		Key: strings.Repeat("k", 32), Digest: "d1", WhitelistSeconds: 3600, CookieDomain: "example.com", BlockMode: "PAGE",
		Group: CCGroup{Rules: []CCRule{{
			ID: "1", Enabled: true, Action: "BLOCK", MatchMode: "STOP",
			Matcher: CCMatcher{Conditions: []Condition{{Field: "uri_path", Op: "prefix", Values: []string{"/"}}}},
			Filter1: CCFilter{ID: "10", Type: "RATE", Params: CCFilterParams{WindowSeconds: 10, TotalThreshold: 200}},
			Filter2: &CCFilter{ID: "11", Type: "SLIDE", Params: CCFilterParams{WindowSeconds: 60, AllowedFailures: 3}},
		}}},
	}
}

// R-ACL-01 / R-ACL-02: the node contract for an ACL.
func TestRACL02ACLPolicyContract(t *testing.T) {
	good := ACLPolicy{DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY", Conditions: []Condition{okCondition()}}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]ACLPolicy{
		"empty rules":    {DefaultAction: "ALLOW"},
		"default action": {DefaultAction: "MAYBE", Rules: good.Rules},
		"rule action":    {DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "BLOCK", Conditions: []Condition{okCondition()}}}},
		"no conditions":  {DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY"}}},
		"unknown field":  {DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY", Conditions: []Condition{{Field: "x", Op: "eq", Values: []string{"1"}}}}}},
		"count in ACL":   {DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY", Conditions: []Condition{{Field: "status_404_count", Op: "gt", Values: []string{"3"}}}}}},
		"bad regex":      {DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY", Conditions: []Condition{{Field: "ua", Op: "regex", Values: []string{"("}}}}}},
		"missing values": {DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY", Conditions: []Condition{{Field: "ip", Op: "eq"}}}}},
	}
	for name, policy := range bad {
		if policy.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

// R-CC-03 / R-CC-04: the node contract for CC settings.
func TestRCC03CCPolicyContract(t *testing.T) {
	good := okCC()
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*CCPolicy){
		"short key":           func(c *CCPolicy) { c.Key = "short" },
		"no digest":           func(c *CCPolicy) { c.Digest = "" },
		"whitelist too low":   func(c *CCPolicy) { c.WhitelistSeconds = 599 },
		"whitelist too high":  func(c *CCPolicy) { c.WhitelistSeconds = 604801 },
		"block mode":          func(c *CCPolicy) { c.BlockMode = "SPLASH" },
		"ban seconds":         func(c *CCPolicy) { c.BanSeconds = 2_592_001 },
		"negative ban":        func(c *CCPolicy) { c.BanSeconds = -1 },
		"crawler action":      func(c *CCPolicy) { c.Crawler = "LOG" },
		"bare label domain":   func(c *CCPolicy) { c.CookieDomain = "com" },
		"upper case domain":   func(c *CCPolicy) { c.CookieDomain = "Example.com" },
		"duplicate rule":      func(c *CCPolicy) { c.Group.Rules = append(c.Group.Rules, c.Group.Rules[0]) },
		"rule action":         func(c *CCPolicy) { c.Group.Rules[0].Action = "ALLOW" },
		"match mode":          func(c *CCPolicy) { c.Group.Rules[0].MatchMode = "STOPP" },
		"filter type":         func(c *CCPolicy) { c.Group.Rules[0].Filter1.Type = "NOPE" },
		"window zero":         func(c *CCPolicy) { c.Group.Rules[0].Filter1.Params.WindowSeconds = 0 },
		"same filters":        func(c *CCPolicy) { c.Group.Rules[0].Filter2.ID = c.Group.Rules[0].Filter1.ID },
		"no matcher":          func(c *CCPolicy) { c.Group.Rules[0].Matcher.Conditions = nil },
		"site list entry":     func(c *CCPolicy) { c.Blacklist = []string{"not an address"} },
		"site list duplicate": func(c *CCPolicy) { c.Whitelist = []string{"203.0.113.1", "203.0.113.1"} },
		"site list too long":  func(c *CCPolicy) { c.Whitelist = tooManyAddresses() },
		"exception action": func(c *CCPolicy) {
			c.Exceptions = []CCException{{ID: "1", Conditions: []Condition{okCondition()}, Action: "LOG"}}
		},
		"exception no match": func(c *CCPolicy) { c.Exceptions = []CCException{{ID: "1", Action: "ALLOW"}} },
		"exception twice": func(c *CCPolicy) {
			e := CCException{ID: "1", Conditions: []Condition{okCondition()}, Action: "ALLOW"}
			c.Exceptions = []CCException{e, e}
		},
		"switch rate":  func(c *CCPolicy) { c.Switch = &CCSwitch{QPS: 0, Group: c.Group} },
		"switch group": func(c *CCPolicy) { c.Switch = &CCSwitch{QPS: 100, Group: CCGroup{Rules: []CCRule{{ID: "bad"}}}} },
	}
	for name, mutate := range mutations {
		policy := okCC()
		mutate(&policy)
		if policy.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	// M7-05: the site's lists, exceptions and automatic switch are accepted when well formed.
	full := okCC()
	full.Whitelist = []string{"203.0.113.0/24", "198.51.100.7"}
	full.Blacklist = []string{"192.0.2.0/24"}
	full.Exceptions = []CCException{{ID: "1", Conditions: []Condition{okCondition()}, Action: "ALLOW"},
		{ID: "2", Conditions: []Condition{okCondition()}, Action: "BLOCK"}}
	full.Switch = &CCSwitch{QPS: 500, Group: full.Group}
	if err := full.Validate(); err != nil {
		t.Fatal(err)
	}
	// CC rules may use the count fields that ACL refuses.
	counted := okCC()
	counted.Group.Rules[0].Matcher.Conditions = []Condition{{Field: "status_404_count", Op: "gt", Values: []string{"5"}}}
	if err := counted.Validate(); err != nil {
		t.Fatal(err)
	}
}

// R-CC-07: a bundle with ACL or CC needs a node that can run them.
func TestRCC07AccessControlNeedsCapability(t *testing.T) {
	for name, field := range map[string]string{"acl": `"acl":{"default_action":"ALLOW","rules":[]}`, "cc": `"cc":{}`} {
		site := `{"origin":{"servers":[]},` + field + `}`
		b := Bundle{SchemaVersion: L2SchemaVersion, Sites: []json.RawMessage{json.RawMessage(site)}}
		found := false
		for _, c := range RequiredCapabilities(b) {
			found = found || c == SiteAccessControlCapability
		}
		if !found {
			t.Errorf("%s must require %s", name, SiteAccessControlCapability)
		}
	}
	plain := Bundle{SchemaVersion: L2SchemaVersion, Sites: []json.RawMessage{json.RawMessage(`{"origin":{"servers":[]}}`)}}
	for _, c := range RequiredCapabilities(plain) {
		if c == SiteAccessControlCapability {
			t.Error("a site without ACL or CC must not require it")
		}
	}
}

// M7-02: a full site policy with ACL and CC parses, requires the capability and
// refuses a malformed section.
func TestM702SitePolicyCarriesAccessControl(t *testing.T) {
	site := l2TestSite()
	acl := ACLPolicy{DefaultAction: "ALLOW", Rules: []ACLRule{{Action: "DENY", Conditions: []Condition{okCondition()}}}}
	cc := okCC()
	site.ACL, site.CC = &acl, &cc
	raw, _ := json.Marshal(site)
	if _, err := ParseV2Site(raw); err != nil {
		t.Fatal("site with ACL and CC rejected", err)
	}
	b := l2TestBundle()
	b.Sites = []json.RawMessage{raw}
	if !slices.Contains(RequiredCapabilities(b), SiteAccessControlCapability) {
		t.Fatal("must require the capability")
	}
	acl.Rules = nil
	raw, _ = json.Marshal(site)
	if _, err := ParseV2Site(raw); err == nil {
		t.Fatal("a site with an empty ACL must be refused")
	}
	acl.Rules = []ACLRule{{Action: "DENY", Conditions: []Condition{okCondition()}}}
	cc.Key = "short"
	raw, _ = json.Marshal(site)
	if _, err := ParseV2Site(raw); err == nil {
		t.Fatal("a site with a weak CC key must be refused")
	}
}

func urlAuthPolicy(mutate func(*CCFilterParams)) CCPolicy {
	params := CCFilterParams{WindowSeconds: 60, AllowedFailures: 3, Mode: "A", SignParam: "sign", TimeParam: "t", MaxSkewSeconds: 300,
		Secret: "test-only-secret"}
	if mutate != nil {
		mutate(&params)
	}
	policy := okCC()
	policy.Group.Rules[0].Filter1 = CCFilter{ID: "20", Type: "URL_AUTH", Params: params}
	policy.Group.Rules[0].Filter2 = nil
	return policy
}

// §9.12 URL 鉴权: the node gets both modes' parameters and the signing secret, and only URL_AUTH may carry them.
func TestM703URLAuthPolicyContract(t *testing.T) {
	for name, mutate := range map[string]func(*CCFilterParams){
		"mode A": nil,
		"mode B": func(p *CCFilterParams) { p.Mode, p.TimeParam, p.IPAuth, p.MaxUses = "B", "", true, 3 },
	} {
		if err := urlAuthPolicy(mutate).Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]func(*CCFilterParams){
		"mode":            func(p *CCFilterParams) { p.Mode = "C" },
		"no secret":       func(p *CCFilterParams) { p.Secret = "" },
		"short secret":    func(p *CCFilterParams) { p.Secret = "abc" },
		"space in secret": func(p *CCFilterParams) { p.Secret = "has a space!" },
		"sign param":      func(p *CCFilterParams) { p.SignParam = "bad name" },
		"same param":      func(p *CCFilterParams) { p.TimeParam = "sign" },
		"A needs time":    func(p *CCFilterParams) { p.TimeParam = "" },
		"B has no time":   func(p *CCFilterParams) { p.Mode = "B" },
		"skew zero":       func(p *CCFilterParams) { p.MaxSkewSeconds = 0 },
		"negative uses":   func(p *CCFilterParams) { p.MaxUses = -1 },
		"rate thresholds": func(p *CCFilterParams) { p.TotalThreshold = 5 },
	}
	for name, mutate := range bad {
		if urlAuthPolicy(mutate).Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	other := okCC()
	other.Group.Rules[0].Filter1.Params.Secret = "leaks to a rate filter"
	if other.Validate() == nil {
		t.Error("only URL_AUTH may carry a secret")
	}
}

func tooManyAddresses() []string {
	out := make([]string, MaxSiteIPList+1)
	for i := range out {
		out[i] = "10." + strconv.Itoa(i/250) + "." + strconv.Itoa(i%250) + ".1"
	}
	return out
}

func okWAFRule(id string) wafcore.Rule {
	return wafcore.Rule{ID: id, Name: "r" + id, Action: "observe",
		MatcherGroups: []wafcore.Group{{Matcher: []wafcore.Condition{{Field: "path", Op: "eq", Value: wafcore.Value{"/x"}}}}}}
}

// M7-10 / §9.14: a site's WAF section is checked with the shared contract; a bundle that carries a
// WAF section, a library or `firewall.waf` needs the node capability, and SQL injection or XSS
// detection also needs libinjection on the node.
func TestM710SiteWAFPolicy(t *testing.T) {
	good := WAFPolicy{Enabled: true, Modules: map[string]string{"sqli": "observe", "xss": "disabled"}, Libraries: []string{"7", "8"},
		AutoBan: &wafcore.AutoBan{Enabled: true, WindowSeconds: 60, Threshold: 20, BanSeconds: 600}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*WAFPolicy){
		"unknown module":    func(p *WAFPolicy) { p.Modules["nope"] = "protect" },
		"unknown mode":      func(p *WAFPolicy) { p.Modules["sqli"] = "block" },
		"duplicate library": func(p *WAFPolicy) { p.Libraries = []string{"7", "7"} },
		"bad library id":    func(p *WAFPolicy) { p.Libraries = []string{"x"} },
		"too many": func(p *WAFPolicy) {
			p.Libraries = nil
			for i := 1; i <= MaxWAFSiteLibraries+1; i++ {
				p.Libraries = append(p.Libraries, strconv.Itoa(i))
			}
		},
		"allow must pass": func(p *WAFPolicy) { p.Allow = []wafcore.Rule{okWAFRule("1")} },
		"ban out of range": func(p *WAFPolicy) {
			p.AutoBan = &wafcore.AutoBan{Enabled: true, WindowSeconds: 1, Threshold: 1, BanSeconds: 1}
		},
	} {
		p := good
		p.Modules = map[string]string{"sqli": "observe", "xss": "disabled"}
		mutate(&p)
		if p.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	allow := okWAFRule("1")
	allow.Action = "pass"
	withAllow := WAFPolicy{Enabled: true, Allow: []wafcore.Rule{allow}}
	if err := withAllow.Validate(); err != nil {
		t.Fatal("an allow rule is a pass rule:", err)
	}
	if !good.NeedsLibinjection() || (WAFPolicy{Enabled: true, Modules: map[string]string{"sqli": "disabled", "xss": "disabled"}}).NeedsLibinjection() ||
		(WAFPolicy{Enabled: false}).NeedsLibinjection() {
		t.Fatal("libinjection need")
	}
}

func TestM710WAFBundleCapabilitiesAndLibraries(t *testing.T) {
	site := l2TestSite()
	waf := WAFPolicy{Enabled: true, Modules: map[string]string{"sqli": "disabled", "xss": "disabled"}, Libraries: []string{"7"}}
	site.WAF = &waf
	raw := marshalTest(t, site)
	if _, err := ParseV2Site(raw); err != nil {
		t.Fatal(err)
	}
	b := l2TestBundle()
	b.Sites = []json.RawMessage{raw}
	if err := b.Validate(); err == nil {
		t.Fatal("a library the site selects must be in the bundle")
	}
	library := WAFLibrary{ID: "7", Name: "L", Rules: []wafcore.Rule{okWAFRule("1")}}
	b.WAFLibraries = []json.RawMessage{marshalTest(t, library)}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	caps := RequiredCapabilities(b)
	if !slices.Contains(caps, WAFCapability) || slices.Contains(caps, WAFLibinjectionCapability) {
		t.Fatal("capabilities", caps)
	}
	waf.Modules = nil
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if caps = RequiredCapabilities(b); !slices.Contains(caps, WAFLibinjectionCapability) {
		t.Fatal("sqli and xss need libinjection", caps)
	}
	// An unused library, a duplicate and a malformed one are refused.
	b.WAFLibraries = append(b.WAFLibraries, marshalTest(t, library))
	if b.Validate() == nil {
		t.Fatal("duplicate library")
	}
	b.WAFLibraries = []json.RawMessage{marshalTest(t, library), json.RawMessage(`{"id":"8","name":"","rules":[]}`)}
	if b.Validate() == nil {
		t.Fatal("malformed library")
	}
	// A bundle without the WAF asks nothing of the node.
	plain := l2TestBundle()
	plain.Sites = []json.RawMessage{marshalTest(t, l2TestSite())}
	if slices.Contains(RequiredCapabilities(plain), WAFCapability) {
		t.Fatal("no WAF, no capability")
	}
	// firewall.waf alone needs it too.
	plain.Firewall = map[string]json.RawMessage{"waf": marshalTest(t, mustWAFGlobal(t))}
	if err := plain.Validate(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(RequiredCapabilities(plain), WAFCapability) {
		t.Fatal("firewall.waf needs the capability")
	}
}

func mustWAFGlobal(t *testing.T) firewallsetting.WAF {
	t.Helper()
	w, err := firewallsetting.ResolveWAF()
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// M7-10 / §9.14: the global WAF section is a resolved value with the default limits.
func TestM710FirewallWAFSection(t *testing.T) {
	w := mustWAFGlobal(t)
	if !w.Enabled || w.Limits.ParamChecks != 1024 || w.Limits.RequestChecks != 4096 || w.Limits.Detections != 8192 || w.Limits.JSONFields != 512 ||
		w.Limits.JSONTotal != 8192 || w.Limits.JSONDepth != 64 || w.Limits.JSONItemBytes != 262144 || w.Limits.JSONBodyBytes != 1048576 ||
		w.Limits.FormFields != 128 || w.Limits.ScanBytes != 16777216 {
		t.Fatalf("defaults %+v", w)
	}
	if err := ValidateFirewall(map[string]json.RawMessage{"waf": marshalTest(t, w)}); err != nil {
		t.Fatal(err)
	}
	w.Limits.JSONDepth = 0
	if ValidateFirewall(map[string]json.RawMessage{"waf": marshalTest(t, w)}) == nil {
		t.Fatal("a zero limit switches the check off and is refused")
	}
	if ValidateFirewall(map[string]json.RawMessage{"waf": json.RawMessage(`{"enabled":true}`)}) == nil {
		t.Fatal("limits are required")
	}
	off, err := firewallsetting.ResolveWAF(map[string]json.RawMessage{"enabled": json.RawMessage(`false`), "limits": json.RawMessage(`{"json_depth":10}`)})
	if err != nil || off.Enabled || off.Limits.JSONDepth != 10 {
		t.Fatal("override", off, err)
	}
	if _, err := firewallsetting.ResolveWAF(map[string]json.RawMessage{"limits": json.RawMessage(`{"json_depth":0}`)}); err == nil {
		t.Fatal("zero refused")
	}
}
