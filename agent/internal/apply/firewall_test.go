package apply

import (
	"encoding/json"
	"testing"

	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"
)

func TestEngineKeepsTheAppliedFirewallSettings(t *testing.T) { // R-CC-02 / M7-04
	e := &Engine{}
	if _, ok := e.Firewall(); ok {
		t.Fatal("nothing applied yet")
	}
	raw, _ := json.Marshal(firewallsetting.CC{Enabled: true, BlockMode: "IPSET", Blacklist: []string{"203.0.113.0/24"}, Whitelist: []string{}})
	e.storeFirewall(configbundle.Bundle{Firewall: map[string]json.RawMessage{"cc": raw}})
	cc, ok := e.Firewall()
	if !ok || cc.BlockMode != "IPSET" || len(cc.Blacklist) != 1 {
		t.Fatalf("firewall %+v %v", cc, ok)
	}
	e.storeFirewall(configbundle.Bundle{})
	if _, ok = e.Firewall(); ok {
		t.Fatal("a bundle without settings clears them")
	}
}
