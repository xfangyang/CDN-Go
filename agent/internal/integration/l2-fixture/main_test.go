package main

import (
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/nginxsetting"
	"encoding/json"
	"path/filepath"
	"testing"
)

// M4-06: controlled fixtures must obey exactly the same strict signed contract.
func TestM406ControlledFixtureContracts(t *testing.T) {
	fixtureRoot = t.TempDir()
	t.Cleanup(func() { fixtureRoot = "/fixture" })
	if err := prepare(filepath.Join(fixtureRoot, "material")); err != nil {
		t.Fatal(err)
	}
	in := input{Role: "l1a", ID: 7, MainIP: "172.19.0.10", OriginIP: "172.19.0.30",
		L1: []configbundle.L1Peer{{ID: "7", IPs: []string{"172.19.0.10"}}},
		L2: []configbundle.L2Node{{ID: "8", MainIP: "172.19.0.20", ProbePort: 18080, Available: true}, {ID: "9", MainIP: "172.19.0.21", ProbePort: 18080, Available: true}}}
	for _, scenario := range []string{"rr", "hash", "cache_only", "cache_inputs", "origin_https", "conditional", "empty"} {
		b := (&source{in: in, scenario: scenario}).bundle()
		if _, err := nginxsetting.Resolve(b.Nginx); err != nil {
			t.Fatalf("nginx %s: %v", scenario, err)
		}
		for _, raw := range b.Sites {
			var site configbundle.HTTPSitePolicy
			if err := json.Unmarshal(raw, &site); err != nil {
				t.Fatalf("decode site %s: %v", scenario, err)
			}
			if err := site.Origin.Validate(); err != nil {
				t.Fatalf("origin %s: %v", scenario, err)
			}
			if err := site.Cache.Validate(); err != nil {
				t.Fatalf("cache %s: %v", scenario, err)
			}
			if _, err := configbundle.ParseSite(rawJSON(site.SitePolicy)); err != nil {
				t.Fatalf("base %s: %v", scenario, err)
			}
			if _, err := configbundle.ParseV2Site(raw); err != nil {
				t.Fatalf("site %s: %v", scenario, err)
			}
		}
		if err := b.Validate(); err != nil {
			t.Fatalf("bundle %s: %v", scenario, err)
		}
	}
}

func rawJSON(value any) []byte { result, _ := json.Marshal(value); return result }
