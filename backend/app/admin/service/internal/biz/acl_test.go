package biz

import (
	"encoding/json"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func aclReq(ip string) ACLRequest {
	return ACLRequest{IP: netip.MustParseAddr(ip), Host: "Example.com", URIPath: "/admin/x", Method: "get", Country: "cn",
		Headers: map[string]string{"x-token": "abc"}}
}

func aclRule(action string, conds ...CCCondition) ACLRuleItem {
	return ACLRuleItem{Action: action, Conditions: conds}
}

// R-ACL-01: the first matching rule decides, even when a later rule disagrees.
func TestRACL01FirstMatchWins(t *testing.T) {
	rules := []ACLRuleItem{
		aclRule("ALLOW", CCCondition{Field: "ip", Op: "in_cidr", Values: []string{"10.0.0.0/8"}}),
		aclRule("DENY", CCCondition{Field: "uri_path", Op: "prefix", Values: []string{"/admin"}}),
		aclRule("ALLOW", CCCondition{Field: "host", Op: "eq", Values: []string{"example.com"}}),
	}
	d := DecideACL(rules, "ALLOW", aclReq("10.1.2.3"))
	if d.Action != "ALLOW" || d.Rule != 1 {
		t.Fatalf("got %+v, want rule 1 ALLOW", d)
	}
	d = DecideACL(rules, "ALLOW", aclReq("8.8.8.8"))
	if d.Action != "DENY" || d.Rule != 2 {
		t.Fatalf("got %+v, want rule 2 DENY", d)
	}
}

// R-ACL-01: a request that matches no rule gets the default action.
func TestRACL01DefaultActionWhenNothingMatches(t *testing.T) {
	rules := []ACLRuleItem{aclRule("ALLOW", CCCondition{Field: "country", Op: "eq", Values: []string{"US"}})}
	for _, def := range []string{"ALLOW", "DENY"} {
		d := DecideACL(rules, def, aclReq("8.8.8.8"))
		if d.Action != def || d.Rule != 0 {
			t.Fatalf("default %s: got %+v", def, d)
		}
	}
	if ACLDenyStatus != 403 {
		t.Fatal("a denied request must answer 403")
	}
}

// R-ACL-01: conditions of one rule are "且"; several values are "any of" and
// negated operators mean "none of".
func TestRACL01ConditionSemantics(t *testing.T) {
	req := aclReq("203.0.113.9")
	cases := []struct {
		name  string
		conds []CCCondition
		want  bool
	}{
		{"and both", []CCCondition{{Field: "method", Op: "eq", Values: []string{"GET"}}, {Field: "country", Op: "eq", Values: []string{"CN"}}}, true},
		{"and one fails", []CCCondition{{Field: "method", Op: "eq", Values: []string{"GET"}}, {Field: "country", Op: "eq", Values: []string{"US"}}}, false},
		{"any of values", []CCCondition{{Field: "country", Op: "eq", Values: []string{"US", "CN"}}}, true},
		{"none of for ne", []CCCondition{{Field: "country", Op: "ne", Values: []string{"US", "CN"}}}, false},
		{"none of for ne ok", []CCCondition{{Field: "country", Op: "ne", Values: []string{"US", "JP"}}}, true},
		{"cidr", []CCCondition{{Field: "ip", Op: "in_cidr", Values: []string{"203.0.113.0/24"}}}, true},
		{"not cidr", []CCCondition{{Field: "ip", Op: "not_in_cidr", Values: []string{"203.0.113.0/24"}}}, false},
		{"header present", []CCCondition{{Field: "header", Key: "x-token", Op: "exists"}}, true},
		{"header absent", []CCCondition{{Field: "header", Key: "x-other", Op: "exists"}}, false},
		{"header not exists", []CCCondition{{Field: "header", Key: "x-other", Op: "not_exists"}}, true},
		{"regex", []CCCondition{{Field: "uri_path", Op: "regex", Values: []string{`^/adm.n/`}}}, true},
		{"not regex", []CCCondition{{Field: "uri_path", Op: "not_regex", Values: []string{`^/adm.n/`}}}, false},
		{"empty never matches", nil, false},
	}
	for _, c := range cases {
		if got := MatchACLConditions(c.conds, req); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

// R-ACL-02: the rule list cannot be empty.
func TestRACL02RulesCannotBeEmpty(t *testing.T) {
	if _, err := ValidateACLRules(nil, 100); err == nil || !strings.Contains(err.Error(), "ACL_EMPTY_RULES") {
		t.Fatalf("empty rules must be refused, got %v", err)
	}
}

func TestM706ValidateRules(t *testing.T) {
	ok := aclRule("DENY", CCCondition{Field: "ip", Op: "eq", Values: []string{"::ffff:1.2.3.4"}})
	got, err := ValidateACLRules([]ACLRuleItem{ok}, 1)
	if err != nil || got[0].Conditions[0].Values[0] != "1.2.3.4" {
		t.Fatalf("got %+v err %v", got, err)
	}
	if _, err = ValidateACLRules([]ACLRuleItem{ok, ok}, 1); err == nil || !strings.Contains(err.Error(), "ACL_RULE_LIMIT") {
		t.Fatalf("limit must be enforced, got %v", err)
	}
	bad := aclRule("MAYBE", CCCondition{Field: "ip", Op: "eq", Values: []string{"1.2.3.4"}})
	if _, err = ValidateACLRules([]ACLRuleItem{bad}, 5); err == nil || !strings.Contains(err.Error(), "ACL_INVALID_ACTION") {
		t.Fatalf("action must be checked, got %v", err)
	}
	count := aclRule("DENY", CCCondition{Field: "status_404_count", Op: "gt", Values: []string{"5"}})
	if _, err = ValidateACLRules([]ACLRuleItem{count}, 5); err == nil || !strings.Contains(err.Error(), "ACL_INVALID_RULE") {
		t.Fatalf("count fields must be refused, got %v", err)
	}
	noConds := aclRule("DENY")
	if _, err = ValidateACLRules([]ACLRuleItem{noConds}, 5); err == nil {
		t.Fatal("a rule needs conditions")
	}
}

// R-ACL-03: 四层转发的 ACL 只支持 IP 和 IP 段，条数受资源配置限制。
func TestRACL03StreamACLAcceptsOnlyIPAndRanges(t *testing.T) {
	good, err := NormalizeStreamACL([]StreamACLRule{{CIDR: "192.0.2.7", Action: "DENY"}, {CIDR: "198.51.100.9/24", Action: "ALLOW"}}, 2)
	if err != nil || good[1].CIDR != "198.51.100.0/24" {
		t.Fatalf("got %+v err %v", good, err)
	}
	for _, bad := range []StreamACLRule{{CIDR: "example.com", Action: "DENY"}, {CIDR: "2001:db8::1", Action: "DENY"}, {CIDR: "192.0.2.1", Action: "BLOCK"}} {
		if _, err = NormalizeStreamACL([]StreamACLRule{bad}, 10); err == nil {
			t.Errorf("%+v must be refused", bad)
		}
	}
	if _, err = NormalizeStreamACL(good, 1); err == nil {
		t.Error("the rule limit must be enforced")
	}
}

type aclFixtureFile struct {
	Request map[string]any `json:"request"`
	Cases   []struct {
		Name       string         `json:"name"`
		Request    map[string]any `json:"request"`
		Conditions []CCCondition  `json:"conditions"`
		Want       bool           `json:"want"`
	} `json:"cases"`
}

func aclRequestFrom(t *testing.T, m map[string]any) ACLRequest {
	t.Helper()
	str := func(k string) string { v, _ := m[k].(string); return v }
	req := ACLRequest{Host: str("host"), URI: str("uri"), URIPath: str("uri_path"), Method: str("method"), UA: str("ua"),
		Referer: str("referer"), Country: str("country"), ASN: str("asn"), Province: str("province"), City: str("city"),
		ISP: str("isp"), HTTPVersion: str("http_version"), AcceptLanguage: str("accept_language"), TLSFingerprint: str("tls_fingerprint"),
		Headers: map[string]string{}}
	if ip := str("ip"); ip != "" {
		req.IP = netip.MustParseAddr(ip)
	}
	if h, ok := m["headers"].(map[string]any); ok {
		for k, v := range h {
			req.Headers[k], _ = v.(string)
		}
	}
	return req
}

// M7-02: the Go reference and the node Lua matcher answer the shared cases the same way.
func TestM702SharedConditionFixtures(t *testing.T) {
	raw, err := os.ReadFile("../../../../../../edge/test/fixtures/cc-conditions.json")
	if err != nil {
		t.Fatal(err)
	}
	var file aclFixtureFile
	if err = json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 30 {
		t.Fatalf("fixture shrank to %d cases", len(file.Cases))
	}
	for _, c := range file.Cases {
		merged := map[string]any{}
		for k, v := range file.Request {
			merged[k] = v
		}
		for k, v := range c.Request {
			merged[k] = v
		}
		if got := MatchACLConditions(c.Conditions, aclRequestFrom(t, merged)); got != c.Want {
			t.Errorf("%s: got %v want %v", c.Name, got, c.Want)
		}
	}
}
