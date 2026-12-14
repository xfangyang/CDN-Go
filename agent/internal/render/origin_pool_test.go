package render

import (
	"testing"

	"cdn-go/pkg/configbundle"
)

// M6-slice S4: weighted, backup and ip_hash pools render as native Nginx upstream lines.
func TestS4OriginPoolUpstreamLines(t *testing.T) {
	single := originPool(configbundle.OriginPolicy{Address: "192.0.2.20"}, 80)
	if single.Balance != "" || len(single.Servers) != 1 || single.Servers[0] != "192.0.2.20:80" {
		t.Fatal("M4 single-address upstream changed", single)
	}
	rr := originPool(configbundle.OriginPolicy{Address: "192.0.2.20", LoadMethod: "ROUND_ROBIN", Servers: []configbundle.OriginServer{
		{Address: "192.0.2.20", Weight: 3}, {Address: "192.0.2.22", Weight: 1, Backup: true}}}, 8080)
	if rr.Balance != "" || len(rr.Servers) != 2 || rr.Servers[0] != "192.0.2.20:8080 weight=3" || rr.Servers[1] != "192.0.2.22:8080 weight=1 backup" {
		t.Fatal("round robin pool", rr)
	}
	hash := originPool(configbundle.OriginPolicy{Address: "192.0.2.20", LoadMethod: "IP_HASH", Servers: []configbundle.OriginServer{
		{Address: "192.0.2.20", Weight: 1}, {Address: "192.0.2.21", Weight: 2}}}, 443)
	if hash.Balance != "ip_hash;" || hash.Servers[1] != "192.0.2.21:443 weight=2" {
		t.Fatal("ip hash pool", hash)
	}
}
