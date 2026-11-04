package l2policy

import (
	"encoding/json"
	"strings"
	"testing"
)

// U-065/M4-06: only explicit administrator metadata can satisfy a condition.
func TestM406ClosedConditionDSLAndExplicitMetadata(t *testing.T) {
	ctx := Context{AreaID: "12", IsOverseas: false, Labels: []string{"Asia", "ssd"}}
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"version":1,"match":{"area_id":{"eq":"12"}}}`, true},
		{`{"version":1,"match":{"area_id":{"in":["2","12"]}}}`, true},
		{`{"version":1,"match":{"is_overseas":false}}`, true},
		{`{"version":1,"match":{"is_overseas":true}}`, false},
		{`{"version":1,"match":{"labels":{"any":["ssd","fast"]}}}`, true},
		{`{"version":1,"match":{"labels":{"all":["Asia","ssd"]}}}`, true},
		{`{"version":1,"match":{"labels":{"any":["asia"]}}}`, false},
		{`{"version":1,"match":{"all":[{"area_id":{"eq":"12"}},{"labels":{"all":["ssd"]}},{"is_overseas":false}]}}`, true},
		{`{"version":1,"match":{"any":[{"area_id":{"eq":"1"}},{"is_overseas":false}]}}`, true},
	} {
		expression, err := ParseExpression([]byte(tc.raw))
		if err != nil {
			t.Fatal("valid expression rejected", tc.raw, err)
		}
		got, err := expression.Matches(ctx)
		if err != nil || got != tc.want {
			t.Fatal("wrong explicit metadata match", tc.raw, got, err)
		}
	}
	for _, bad := range []string{
		`{}`, `{"version":2,"match":{"is_overseas":true}}`,
		`{"version":1,"match":{}}`,
		`{"version":1,"match":{"area_name":"overseas"}}`,
		`{"version":1,"match":{"lua":"return true"}}`,
		`{"version":1,"match":{"is_overseas":true,"area_id":{"eq":"1"}}}`,
		`{"version":1,"match":{"all":[]}}`,
		`{"version":1,"match":{"any":[]}}`,
		`{"version":1,"match":{"labels":{"any":[]}}}`,
		`{"version":1,"match":{"labels":{"any":["a"],"all":["b"]}}}`,
		`{"version":1,"match":{"labels":{"any":[" a"]}}}`,
		`{"version":1,"match":{"labels":{"any":["a","a"]}}}`,
		`{"version":1,"match":{"area_id":{"eq":"01"}}}`,
		`{"version":1,"match":{"area_id":{"in":[]}}}`,
		`{"version":1,"match":{"area_id":{"in":["1","1"]}}}`,
		`{"version":1,"match":{"area_id":{"eq":"1","in":["1"]}}}`,
		`{"version":1,"match":{"is_overseas":null}}`,
		`{"version":1,"version":1,"match":{"is_overseas":true}}`,
		`{"VERSION":1,"match":{"is_overseas":true}}`,
		`{"version":1,"match":{"Is_Overseas":true}}`,
		`{"version":1,"match":{"is_overseas":true}} {}`,
	} {
		if _, err := ParseExpression([]byte(bad)); err == nil {
			t.Fatal("invalid expression accepted", bad)
		}
	}
	deep := `{"is_overseas":true}`
	for range 18 {
		deep = `{"all":[` + deep + `]}`
	}
	if _, err := ParseExpression([]byte(`{"version":1,"match":` + deep + `}`)); err == nil {
		t.Fatal("unbounded expression accepted")
	}
	wide := `{"version":1,"match":{"all":[` + strings.Repeat(`{"is_overseas":true},`, 256) + `{"is_overseas":true}]}}`
	if _, err := ParseExpression([]byte(wide)); err == nil {
		t.Fatal("unbounded expression width accepted")
	}
	if matched, err := BuiltinOverseas().Matches(ctx); err != nil || matched {
		t.Fatal("unmarked area inferred to be overseas")
	}
	ctx.IsOverseas = true
	if matched, err := BuiltinOverseas().Matches(ctx); err != nil || !matched {
		t.Fatal("explicit overseas ignored")
	}
	labels, err := NormalizeLabels([]string{" ssd ", "Asia", "ssd", "asia"})
	if err != nil || strings.Join(labels, ",") != "Asia,asia,ssd" {
		t.Fatal(labels, err)
	}
	if _, err = NormalizeLabels([]string{"  "}); err == nil {
		t.Fatal("empty normalized label accepted")
	}
	canonical, err := CanonicalExpression([]byte(`{ "match":{"all":[{"area_id":{"eq":"12"}},{"area_id":{"in":["2","12"]}}]},"version":1 }`))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseExpression([]byte(canonical))
	if err != nil || strings.Join(parsed.AreaIDs(), ",") != "2,12" {
		t.Fatal(parsed.AreaIDs(), err)
	}
}

// U-065/R-L2-01: condition priority precedes availability. Losing every node in
// the selected conditional pool cannot reveal an unconditional candidate.
func TestM406ConditionalPoolBeforeHealthAndDeduplicatedWeights(t *testing.T) {
	overseas := BuiltinOverseas()
	ssd, err := ParseExpression([]byte(`{"version":1,"match":{"labels":{"any":["ssd"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	members := []Member{{NodeID: "2", Weight: 1}, {NodeID: "10", Weight: 3, Condition: &overseas}, {NodeID: "10", Weight: 3, Condition: &ssd}, {NodeID: "11", Weight: 2, Condition: &ssd}}
	ctx := Context{AreaID: "1", IsOverseas: true, Labels: []string{"ssd"}}
	pool, err := Candidates(members, ctx)
	if err != nil || len(pool) != 2 || pool[0].NodeID != "10" || pool[0].Weight != 3 || pool[1].NodeID != "11" {
		t.Fatal(pool, err)
	}
	if got := HealthyCandidates(pool, map[string]bool{"2": true}); len(got) != 0 {
		t.Fatal("unconditional fallback after conditional failure", got)
	}
	ctx.IsOverseas = false
	ctx.Labels = []string{}
	pool, err = Candidates(members, ctx)
	if err != nil || len(pool) != 1 || pool[0].NodeID != "2" {
		t.Fatal("unmatched conditional did not choose unconditional", pool, err)
	}
	members[2].Weight = 4
	if _, err = Candidates(members, ctx); err == nil {
		t.Fatal("conflicting weights accepted even when condition currently does not match")
	}
	for _, weight := range []int{0, -1, 101} {
		if ValidateMembers([]Member{{NodeID: "1", Weight: weight}}) == nil {
			t.Fatal("bad weight", weight)
		}
	}
	if _, err = Candidates([]Member{}, Context{AreaID: "1", Labels: []string{}}); err != nil {
		t.Fatal("empty configured pool is valid", err)
	}
}

// U-065: these independently calculated SHA-256 vectors are also executed by
// the Lua consumer. Node IDs above JavaScript's exact integer range stay strings.
func TestM406OriginalURLWeightedHashVectorsAndRoundRobin(t *testing.T) {
	pool := []Candidate{{NodeID: "9007199254740993", Weight: 5}, {NodeID: "10", Weight: 2}, {NodeID: "2", Weight: 1}}
	for _, tc := range []struct {
		scheme, host, uri, key string
		port                   int
		hash                   uint64
		node                   string
	}{
		{"http", "Example.TEST.invalid.:8080", "/a%2Fb?b=2&a=1", "4:http20:example.test.invalid4:808014:/a%2Fb?b=2&a=1", 8080, 3380890856674404, "9007199254740993"},
		{"https", "example.test.invalid", "/a%2fb?a=1&b=2", "5:https20:example.test.invalid3:44314:/a%2fb?a=1&b=2", 443, 4103700204421722, "10"},
		{"http", "example.test.invalid", "/", "4:http20:example.test.invalid2:801:/", 80, 3346414823879587, "9007199254740993"},
	} {
		key, err := URLIdentity(tc.scheme, tc.host, tc.port, tc.uri)
		if err != nil || key != tc.key || Hash52(key) != tc.hash {
			t.Fatal("URL vector mismatch", key, Hash52(key), err)
		}
		node, err := SelectURLHash(pool, key)
		if err != nil || node.NodeID != tc.node {
			t.Fatal("weighted vector mismatch", node, err)
		}
		reordered := []Candidate{pool[1], pool[2], pool[0]}
		again, err := SelectURLHash(reordered, key)
		if err != nil || again != node {
			t.Fatal("input ordering changed weighted choice", again, err)
		}
	}
	base, err := URLIdentity("http", "a.test.invalid", 80, "/a%2Fb?a=1&b=2")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scheme, host, uri string
		port              int
	}{
		{"https", "a.test.invalid", "/a%2Fb?a=1&b=2", 80},
		{"http", "a.test.invalid", "/a%2Fb?a=1&b=2", 8080},
		{"http", "b.test.invalid", "/a%2Fb?a=1&b=2", 80},
		{"http", "a.test.invalid", "/a/b?a=1&b=2", 80},
		{"http", "a.test.invalid", "/a%2fb?a=1&b=2", 80},
		{"http", "a.test.invalid", "/a%2Fb?b=2&a=1", 80},
	} {
		key, err := URLIdentity(tc.scheme, tc.host, tc.port, tc.uri)
		if err != nil || key == base {
			t.Fatal("original URL identity collapsed", key, err)
		}
	}
	counts := map[string]int{}
	for counter := uint64(0); counter < 80; counter++ {
		selected, err := SelectRoundRobin(pool, counter)
		if err != nil {
			t.Fatal(err)
		}
		counts[selected.NodeID]++
	}
	if counts["2"] != 10 || counts["10"] != 20 || counts["9007199254740993"] != 50 {
		t.Fatal("weighted RR distribution", counts)
	}
	for _, bad := range [][]Candidate{nil, {{NodeID: "1", Weight: 0}}, {{NodeID: "1", Weight: 1}, {NodeID: "1", Weight: 1}}} {
		if _, err := SelectRoundRobin(bad, 0); err == nil {
			t.Fatal("invalid candidates accepted")
		}
	}
	for _, host := range []string{"a.test.invalid:0", "a.test.invalid:080", "http://a.test.invalid", "a.test.invalid@evil.invalid", "a.test.invalid\r\nX-Fake:1"} {
		if _, err := CanonicalHost(host); err == nil {
			t.Fatal("unsafe host accepted", host)
		}
	}
	var out Expression
	if StrictJSON([]byte(`{"version":1,"match":{"is_overseas":true},"unknown":1}`), &out) == nil {
		t.Fatal("unknown field accepted")
	}
	if err := json.Unmarshal([]byte(`{}`), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Matches(Context{}); err == nil {
		t.Fatal("invalid typed expression matched")
	}
}
