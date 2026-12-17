package configbundle

import (
	"encoding/json"
	"testing"

	"cdn-go/pkg/firewallsetting"
)

func firewallSection(t *testing.T, mutate func(*firewallsetting.CC)) map[string]json.RawMessage {
	t.Helper()
	cc, err := firewallsetting.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(&cc)
	}
	raw, _ := json.Marshal(cc)
	return map[string]json.RawMessage{"cc": raw}
}

// §9.12: the firewall section carries only a valid resolved "cc" value.
func TestM704BundleFirewallSection(t *testing.T) {
	if err := ValidateFirewall(map[string]json.RawMessage{}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFirewall(firewallSection(t, func(c *firewallsetting.CC) { c.Whitelist = []string{"203.0.113.9"}; c.BlockMode = "DROP" })); err != nil {
		t.Fatal(err)
	}
	for name, section := range map[string]map[string]json.RawMessage{
		"unknown key":   {"waf": json.RawMessage(`{}`)},
		"unknown field": {"cc": json.RawMessage(`{"enabled":true,"extra":1}`)},
		"bad value":     firewallSection(t, func(c *firewallsetting.CC) { c.BanSeconds = 0 }),
		"not json":      {"cc": json.RawMessage(`[`)},
		"trailing":      {"cc": json.RawMessage(`{"enabled":true,"ban_seconds":360,"whitelist_seconds":21600,"block_mode":"PAGE","whitelist":[],"blacklist":[]} {}`)},
	} {
		if ValidateFirewall(section) == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	b := testBundle()
	b.Firewall = firewallSection(t, nil)
	if err := b.Validate(); err != nil {
		t.Fatalf("a bundle may carry the firewall section: %v", err)
	}
	b.Firewall = map[string]json.RawMessage{"cc": json.RawMessage(`{}`)}
	if b.Validate() == nil {
		t.Fatal("an invalid firewall section must fail bundle validation")
	}
}
