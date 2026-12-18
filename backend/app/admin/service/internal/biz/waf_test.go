package biz

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type wafFixtureRequest struct {
	Host           string              `json:"host"`
	Scheme         string              `json:"scheme"`
	Method         string              `json:"method"`
	URI            string              `json:"uri"`
	Path           string              `json:"path"`
	IP             string              `json:"ip"`
	Country        string              `json:"country"`
	Province       string              `json:"province"`
	City           string              `json:"city"`
	ISP            string              `json:"isp"`
	ASN            string              `json:"asn"`
	TLSFingerprint string              `json:"tls_fingerprint"`
	Headers        map[string][]string `json:"headers"`
	Args           map[string][]string `json:"args"`
	Cookies        map[string][]string `json:"cookies"`
	Body           string              `json:"body"`
}

type wafFixture struct {
	NowEpoch int64             `json:"now_epoch"`
	Request  wafFixtureRequest `json:"request"`
	Cases    []struct {
		Name   string           `json:"name"`
		Groups [][]WAFCondition `json:"groups"`
		Want   bool             `json:"want"`
	} `json:"cases"`
}

func wafOn(groups [][]WAFCondition) WAFRule {
	rule := WAFRule{ID: "r1", Name: "case", Action: "observe"}
	for _, g := range groups {
		rule.MatcherGroups = append(rule.MatcherGroups, WAFGroup{Matcher: g})
	}
	return rule
}

// M7-09: the node Lua is held to the same cases. R-WAF-01
func TestM709WAFRuleFixtureMatchesLuaReference(t *testing.T) {
	raw, err := os.ReadFile("../../../../../../edge/test/fixtures/waf-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx wafFixture
	if err = json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	r := fx.Request
	req := WAFRequest{Host: r.Host, Scheme: r.Scheme, Method: r.Method, URI: r.URI, Path: r.Path, Body: r.Body, IP: r.IP,
		Country: r.Country, Province: r.Province, City: r.City, ISP: r.ISP, ASN: r.ASN, TLSFingerprint: r.TLSFingerprint,
		Headers: r.Headers, Args: r.Args, Cookies: r.Cookies, Now: time.Unix(fx.NowEpoch, 0)}
	if len(fx.Cases) < 60 {
		t.Fatalf("fixture has only %d cases", len(fx.Cases))
	}
	for _, c := range fx.Cases {
		rule, err := ValidateWAFRule(1, wafOn(c.Groups))
		if err != nil {
			t.Fatalf("%s: a fixture rule must validate: %v", c.Name, err)
		}
		if got := MatchWAFRule(rule, req); got != c.Want {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Want)
		}
	}
}

func cond(field, op string, value ...string) WAFCondition {
	return WAFCondition{Field: field, Op: op, Value: value}
}

func validRule() WAFRule {
	return WAFRule{ID: "r1", Name: "n", Action: "protect", MatcherGroups: []WAFGroup{{Matcher: []WAFCondition{cond("path", "contains", "/x")}}}}
}

// R-WAF-03: the three actions; only protect carries an answer, 403 by default.
func TestM709WAFRuleActionsAndAnswers(t *testing.T) {
	r := validRule()
	got, err := ValidateWAFRule(1, r)
	if err != nil || got.ActionConfig.Status != 403 || !got.Enabled() {
		t.Fatalf("default protect: %+v %v", got, err)
	}
	for _, status := range []int{403, 404, 444} {
		r.ActionConfig = WAFActionConfig{Status: status}
		if _, err = ValidateWAFRule(1, r); err != nil {
			t.Errorf("status %d: %v", status, err)
		}
	}
	for _, status := range []int{301, 302, 307} {
		r.ActionConfig = WAFActionConfig{Status: status}
		if _, err = ValidateWAFRule(1, r); err == nil {
			t.Errorf("redirect %d without a location must be refused", status)
		}
		r.ActionConfig = WAFActionConfig{Status: status, Location: "https://example.com/blocked"}
		if _, err = ValidateWAFRule(1, r); err != nil {
			t.Errorf("redirect %d: %v", status, err)
		}
	}
	for _, bad := range []WAFActionConfig{{Status: 200}, {Status: 403, Location: "/x"}, {Status: 302, Location: "//evil.example"},
		{Status: 302, Location: "javascript:alert(1)"}, {Status: 302, Location: "/a b"}, {Status: 302, Location: "/a\r\nSet-Cookie: x"}} {
		r.ActionConfig = bad
		if _, err = ValidateWAFRule(1, r); err == nil {
			t.Errorf("answer %+v must be refused", bad)
		}
	}
	for _, action := range []string{"pass", "observe"} {
		r = validRule()
		r.Action = action
		if _, err = ValidateWAFRule(1, r); err != nil {
			t.Errorf("%s: %v", action, err)
		}
		r.ActionConfig = WAFActionConfig{Status: 404}
		if _, err = ValidateWAFRule(1, r); err == nil {
			t.Errorf("%s with an answer must be refused", action)
		}
	}
	r = validRule()
	r.Action = "block"
	if _, err = ValidateWAFRule(1, r); err == nil {
		t.Error("unknown action must be refused")
	}
}

// §9.14 数量限制：每条规则最多 10 个条件组，每组最多 10 个条件。
func TestM709WAFRuleGroupAndConditionLimits(t *testing.T) {
	r := validRule()
	r.MatcherGroups = nil
	if _, err := ValidateWAFRule(1, r); err == nil {
		t.Error("a rule needs a group")
	}
	r = validRule()
	for i := 0; i < 11; i++ {
		r.MatcherGroups = append(r.MatcherGroups, r.MatcherGroups[0])
	}
	if _, err := ValidateWAFRule(1, r); err == nil {
		t.Error("12 groups must be refused")
	}
	r = validRule()
	r.MatcherGroups = r.MatcherGroups[:1]
	for i := 0; i < 10; i++ {
		r.MatcherGroups[0].Matcher = append(r.MatcherGroups[0].Matcher, cond("path", "contains", "/x"))
	}
	if _, err := ValidateWAFRule(1, r); err == nil {
		t.Error("11 conditions must be refused")
	}
	r.MatcherGroups[0].Matcher = r.MatcherGroups[0].Matcher[:10]
	if _, err := ValidateWAFRule(1, r); err != nil {
		t.Errorf("10 conditions: %v", err)
	}
	r.MatcherGroups = append(r.MatcherGroups, WAFGroup{})
	if _, err := ValidateWAFRule(1, r); err == nil {
		t.Error("an empty group must be refused")
	}
}

func TestM709WAFConditionValidation(t *testing.T) {
	ok := []WAFCondition{
		cond("path", "regex", "^/a.*b$"), cond("ip", "in_cidr", "10.0.0.0/8", "2001:db8::/32"), cond("ip", "eq", "203.0.113.1"),
		cond("ip", "in", "1.1.1.1", "2.2.2.2"), cond("date", "gt", "2026-12-01"), cond("time", "lt", "23:59:59"),
		cond("weekday", "in", "6", "7"), {Field: "header", Key: "X-A", Op: "exists"}, {Field: "arg", Key: "q", Op: "gt", Value: WAFValue{"3"}, Transform: []string{"length"}},
		{Field: "cookie", Key: "s", Op: "eq", Value: WAFValue{"a"}, Transform: []string{"url_decode", "lower"}},
	}
	for _, c := range ok {
		if _, err := ValidateWAFCondition(c); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	bad := map[string]WAFCondition{
		"unknown field":        cond("referer", "eq", "x"),
		"key missing":          cond("header", "eq", "x"),
		"key not wanted":       {Field: "path", Key: "k", Op: "eq", Value: WAFValue{"x"}},
		"unknown op":           cond("path", "like", "x"),
		"gt on text":           cond("path", "gt", "x"),
		"gt with hex":          cond("path", "gt", "0x10"),
		"in_cidr on text":      cond("path", "in_cidr", "10.0.0.0/8"),
		"regex on ip":          cond("ip", "regex", "^1"),
		"bad regex":            cond("path", "regex", "(unclosed"),
		"lookahead":            cond("path", "regex", "(?=a)b"),
		"backreference":        cond("path", "regex", `(a)\1`),
		"regex too long":       cond("path", "regex", strings.Repeat("a", 513)),
		"exists with value":    cond("path", "exists", "x"),
		"missing value":        cond("path", "eq"),
		"two values for eq":    cond("path", "eq", "a", "b"),
		"bad cidr":             cond("ip", "in_cidr", "10.0.0.0/33"),
		"cidr in eq":           cond("ip", "eq", "10.0.0.0/8"),
		"bad date":             cond("date", "eq", "2026-13-01"),
		"date without padding": cond("date", "eq", "2026-1-1"),
		"bad time":             cond("time", "eq", "25:00:00"),
		"bad weekday":          cond("weekday", "eq", "0"),
		"weekday 8":            cond("weekday", "eq", "8"),
		"value too long":       cond("path", "eq", strings.Repeat("a", 1025)),
		"transform on ip":      {Field: "ip", Op: "eq", Value: WAFValue{"1.1.1.1"}, Transform: []string{"lower"}},
		"unknown transform":    {Field: "path", Op: "eq", Value: WAFValue{"x"}, Transform: []string{"upper"}},
		"length not last":      {Field: "path", Op: "gt", Value: WAFValue{"1"}, Transform: []string{"length", "lower"}},
		"duplicate transform":  {Field: "path", Op: "eq", Value: WAFValue{"x"}, Transform: []string{"lower", "lower"}},
		"length with contains": {Field: "path", Op: "contains", Value: WAFValue{"1"}, Transform: []string{"length"}},
		"length not a number":  {Field: "path", Op: "gt", Value: WAFValue{"x"}, Transform: []string{"length"}},
		"negative length":      {Field: "path", Op: "gt", Value: WAFValue{"-1"}, Transform: []string{"length"}},
	}
	for name, c := range bad {
		if _, err := ValidateWAFCondition(c); err == nil {
			t.Errorf("%s must be refused: %+v", name, c)
		}
	}
	tooMany := WAFCondition{Field: "path", Op: "in"}
	for i := 0; i < 1001; i++ {
		tooMany.Value = append(tooMany.Value, strconv.Itoa(i))
	}
	if _, err := ValidateWAFCondition(tooMany); err == nil {
		t.Error("1001 list values must be refused")
	}
	tooMany.Value = tooMany.Value[:1000]
	if _, err := ValidateWAFCondition(tooMany); err != nil {
		t.Errorf("1000 list values: %v", err)
	}
}

// §9.14: a manual library holds at most 50 rules, ids are unique, missing ids are generated.
func TestM709WAFRuleListLimitsAndIDs(t *testing.T) {
	var rules []WAFRule
	for i := 0; i < WAFManualRuleLimit; i++ {
		r := validRule()
		r.ID = ""
		rules = append(rules, r)
	}
	out, err := ValidateWAFRules(rules, WAFManualRuleLimit, true)
	if err != nil || out[0].ID != "m1" || out[49].ID != "m50" {
		t.Fatalf("50 manual rules: %v %v", out, err)
	}
	r := validRule()
	r.ID = "extra"
	if _, err = ValidateWAFRules(append(rules, r), WAFManualRuleLimit, true); err == nil {
		t.Error("51 manual rules must be refused")
	}
	dup := []WAFRule{validRule(), validRule()}
	if _, err = ValidateWAFRules(dup, 10, false); err == nil {
		t.Error("a repeated rule id must be refused")
	}
	empty := validRule()
	empty.ID = ""
	if _, err = ValidateWAFRules([]WAFRule{empty}, 10, false); err == nil {
		t.Error("a subscription rule needs its id")
	}
}

const wafSubscriptionSample = `{"version":1,"generated_at":"2026-12-18T00:00:00Z","rules":[
 {"id":"cve-1","name":"one","enable":true,"action":"protect","action_config":{"status":403},
  "matcher_groups":[{"matcher":[{"field":"path","op":"contains","value":"/cgi-bin/x","transform":["lower"]}]}]},
 {"id":"cve-2","name":"two","action":"observe","matcher_groups":[{"matcher":[{"field":"ip","op":"in_cidr","value":["10.0.0.0/8","192.168.0.0/16"]}]}]}]}`

func TestM709WAFSubscriptionParsing(t *testing.T) {
	rules, err := ParseWAFSubscription([]byte(wafSubscriptionSample))
	if err != nil || len(rules) != 2 {
		t.Fatalf("sample: %v %v", rules, err)
	}
	if got := rules[0].MatcherGroups[0].Matcher[0].Value; len(got) != 1 || got[0] != "/cgi-bin/x" {
		t.Errorf("a string value becomes a list: %v", got)
	}
	if !rules[1].Enabled() || rules[1].Action != "observe" {
		t.Errorf("enable defaults to true: %+v", rules[1])
	}
	out, _ := json.Marshal(rules[0].MatcherGroups[0].Matcher[0])
	if !strings.Contains(string(out), `"value":["/cgi-bin/x"]`) {
		t.Errorf("values are written as lists: %s", out)
	}
	bad := map[string]string{
		"not json":           `nope`,
		"wrong version":      `{"version":2,"rules":[]}`,
		"no version":         `{"rules":[]}`,
		"unknown top field":  `{"version":1,"rules":[],"extra":1}`,
		"unknown rule field": `{"version":1,"rules":[{"id":"a","name":"n","action":"pass","matcher_groups":[{"matcher":[{"field":"path","op":"eq","value":"/"}]}],"x":1}]}`,
		"bad time":           `{"version":1,"generated_at":"yesterday","rules":[]}`,
		"trailing data":      `{"version":1,"rules":[]} {}`,
		"bad rule":           `{"version":1,"rules":[{"id":"a","name":"n","action":"pass","matcher_groups":[{"matcher":[{"field":"path","op":"nope","value":"/"}]}]}]}`,
		"duplicate id":       `{"version":1,"rules":[` + strings.Repeat(`{"id":"a","name":"n","action":"pass","matcher_groups":[{"matcher":[{"field":"path","op":"eq","value":"/"}]}]},`, 1) + `{"id":"a","name":"n","action":"pass","matcher_groups":[{"matcher":[{"field":"path","op":"eq","value":"/"}]}]}]}`,
		"value of a number":  `{"version":1,"rules":[{"id":"a","name":"n","action":"pass","matcher_groups":[{"matcher":[{"field":"path","op":"eq","value":5}]}]}]}`,
	}
	for name, doc := range bad {
		if _, err := ParseWAFSubscription([]byte(doc)); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

// §9.14: at most 5000 rules and 8 MB; one bad rule refuses the whole document.
func TestM709WAFSubscriptionLimits(t *testing.T) {
	one := func(i int) string {
		return `{"id":"r` + strconv.Itoa(i) + `","name":"n","action":"observe","matcher_groups":[{"matcher":[{"field":"path","op":"eq","value":"/"}]}]}`
	}
	build := func(n int) []byte {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = one(i)
		}
		return []byte(`{"version":1,"rules":[` + strings.Join(parts, ",") + `]}`)
	}
	if rules, err := ParseWAFSubscription(build(WAFSubscriptionRuleLimit)); err != nil || len(rules) != 5000 {
		t.Fatalf("5000 rules: %v", err)
	}
	if _, err := ParseWAFSubscription(build(WAFSubscriptionRuleLimit + 1)); err == nil {
		t.Error("5001 rules must be refused")
	}
	if _, err := ParseWAFSubscription(make([]byte, WAFSubscriptionMaxBytes+1)); err == nil {
		t.Error("more than 8 MB must be refused")
	}
	bad := build(3)
	bad = []byte(strings.Replace(string(bad), `"id":"r1","name":"n","action":"observe"`, `"id":"r1","name":"n","action":"zzz"`, 1))
	if _, err := ParseWAFSubscription(bad); err == nil {
		t.Error("one bad rule refuses all")
	}
}

func TestM709WAFIntervalAndAutoBan(t *testing.T) {
	for minutes, want := range map[uint32]bool{4: false, 5: true, 360: true, 10080: true, 10081: false, 0: false} {
		if ValidWAFInterval(minutes) != want {
			t.Errorf("interval %d: want %v", minutes, want)
		}
	}
	ban := DefaultWAFAutoBan()
	if ban.WindowSeconds != 60 || ban.Threshold != 20 || ban.BanSeconds != 600 || ValidateWAFAutoBan(ban) != nil {
		t.Errorf("defaults: %+v", ban)
	}
	for _, bad := range []WAFAutoBan{{WindowSeconds: 9, Threshold: 20, BanSeconds: 600}, {WindowSeconds: 60, Threshold: 0, BanSeconds: 600},
		{WindowSeconds: 60, Threshold: 20, BanSeconds: 9}, {WindowSeconds: 3601, Threshold: 20, BanSeconds: 600}, {WindowSeconds: 60, Threshold: 100001, BanSeconds: 600},
		{WindowSeconds: 60, Threshold: 20, BanSeconds: 86401}} {
		if ValidateWAFAutoBan(bad) == nil {
			t.Errorf("%+v must be refused", bad)
		}
	}
}
