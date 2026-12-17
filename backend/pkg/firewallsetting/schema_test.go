package firewallsetting

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"cdn-go/pkg/configvalue"
)

func layer(t *testing.T, raw string) map[string]json.RawMessage {
	t.Helper()
	out, err := configvalue.Object([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// §9.12 全局 CC 配置: documented defaults when nothing is configured.
func TestM704Defaults(t *testing.T) {
	cc, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if !cc.Enabled || cc.BanSeconds != 360 || cc.WhitelistSeconds != 21600 || cc.BlockMode != BlockPage ||
		cc.AutoIPSetThreshold != 0 || cc.TLSHandshakeLimit != 0 || len(cc.Whitelist) != 0 || len(cc.Blacklist) != 0 {
		t.Fatalf("%+v", cc)
	}
	if err = cc.Validate(); err != nil {
		t.Fatal(err)
	}
	if cc.NeedsIPSet() {
		t.Fatal("defaults must not need ipset")
	}
}

// R-CFG-01: node values override area values override global values.
func TestM704LayersOverride(t *testing.T) {
	cc, err := Resolve(layer(t, `{"ban_seconds":600,"block_mode":"DROP"}`), layer(t, `{"ban_seconds":900}`), layer(t, `{"enabled":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if cc.Enabled || cc.BanSeconds != 900 || cc.BlockMode != BlockDrop {
		t.Fatalf("%+v", cc)
	}
}

func TestM704RefusesBadValues(t *testing.T) {
	for _, raw := range []string{
		`{"ban_seconds":0}`, `{"ban_seconds":2592001}`, `{"whitelist_seconds":599}`, `{"whitelist_seconds":604801}`,
		`{"block_mode":"BAN"}`, `{"auto_ipset_threshold":-1}`, `{"tls_handshake_limit":100001}`, `{"unknown":1}`,
		`{"global_whitelist":"not an ip"}`, `{"global_blacklist":"1.2.3.4/33"}`, `{"enabled":"yes"}`, `{"global_whitelist":null}`,
	} {
		if _, err := Resolve(layer(t, raw)); err == nil {
			t.Errorf("%s must be refused", raw)
		}
	}
}

// §9.12: 一行一个，支持 # 注释.
func TestM704ListParsing(t *testing.T) {
	got, err := ParseList("# office\n203.0.113.9\n\n  198.51.100.0/24  # branch\n2001:db8::/32\n203.0.113.9\n::ffff:192.0.2.1\n10.1.2.3/8\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"203.0.113.9", "198.51.100.0/24", "2001:db8::/32", "192.0.2.1", "10.0.0.0/8"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", got, want)
	}
	for _, bad := range []string{"1.2.3", "1.2.3.4/", "fe80::1%eth0", "a.b.c.d", "1.2.3.4 5.6.7.8", "1.2.3.4/24/1"} {
		if _, err = ParseList(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	if _, err = ParseList(strings.Repeat("1.2.3.4\n", 1) + strings.Repeat("x", MaxListBytes)); err == nil {
		t.Error("oversized list must be refused")
	}
}

func TestM704ListEntryCap(t *testing.T) {
	build := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "10.%d.%d.%d\n", i/65536, i/256%256, i%256)
		}
		return b.String()
	}
	if got, err := ParseList(build(MaxListEntries)); err != nil || len(got) != MaxListEntries {
		t.Fatalf("the cap itself is allowed: %d %v", len(got), err)
	}
	if _, err := ParseList(build(MaxListEntries + 1)); err == nil {
		t.Fatal("one entry over the cap must be refused")
	}
}

func TestM704ResolvedValueContract(t *testing.T) {
	good, _ := Resolve(layer(t, `{"global_whitelist":"203.0.113.9\n198.51.100.0/24","block_mode":"IPSET"}`))
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	if !good.NeedsIPSet() {
		t.Fatal("block mode IPSET needs ipset")
	}
	auto, _ := Resolve(layer(t, `{"auto_ipset_threshold":50}`))
	if !auto.NeedsIPSet() {
		t.Fatal("the automatic switch needs ipset")
	}
	for name, mutate := range map[string]func(*CC){
		"ban":           func(c *CC) { c.BanSeconds = 0 },
		"white":         func(c *CC) { c.WhitelistSeconds = 5 },
		"mode":          func(c *CC) { c.BlockMode = "X" },
		"tls":           func(c *CC) { c.TLSHandshakeLimit = -1 },
		"nil list":      func(c *CC) { c.Whitelist = nil },
		"bad entry":     func(c *CC) { c.Blacklist = []string{"nope"} },
		"not canonical": func(c *CC) { c.Blacklist = []string{"10.1.2.3/8"} },
		"duplicate":     func(c *CC) { c.Blacklist = []string{"1.2.3.4", "1.2.3.4"} },
	} {
		c, _ := Resolve()
		mutate(&c)
		if c.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

// Every declared leaf accepts its default and refuses null.
func TestM704EveryFieldChecksItsDefault(t *testing.T) {
	for _, f := range Fields {
		if err := f.Check(f.Default); err != nil {
			t.Errorf("%s: %v", f.Path, err)
		}
		if f.Check([]byte("null")) == nil {
			t.Errorf("%s must refuse null", f.Path)
		}
	}
}
