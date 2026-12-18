package unblock

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeNode struct {
	lifted []string
	fail   map[string]bool
}

func (f *fakeNode) Unban(_ context.Context, site, ip string) error {
	if f.fail[ip] {
		return errors.New("down")
	}
	f.lifted = append(f.lifted, site+"/"+ip)
	return nil
}

type fakeKernel struct{ removed []string }

func (f *fakeKernel) Remove(_ context.Context, network string) error {
	f.removed = append(f.removed, network)
	return nil
}

func TestM707DecodeRefusesBadPayloads(t *testing.T) { // §9.12 解封任务
	good := `{"site_id":7,"ips":["203.0.113.9","2001:db8::1"]}`
	if _, err := Decode(IP, []byte(good)); err != nil {
		t.Fatal(err)
	}
	long := `{"site_id":7,"ips":["` + strings.Repeat(`203.0.113.9","`, MaxAddresses) + `203.0.113.9"]}`
	for name, raw := range map[string]string{
		"not json":    `x`,
		"no site":     `{"ips":["203.0.113.9"]}`,
		"no address":  `{"site_id":7,"ips":[]}`,
		"bad address": `{"site_id":7,"ips":["not-an-ip"]}`,
		"zone":        `{"site_id":7,"ips":["fe80::1%eth0"]}`,
		"too many":    long,
	} {
		if _, err := Decode(IP, []byte(raw)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := Decode("PURGE_URL", []byte(good)); err == nil {
		t.Error("another type accepted")
	}
}

func TestM707NetworkMatchesWhatTheNodeBans(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.9":                      "203.0.113.9",
		"::ffff:203.0.113.9":               "203.0.113.9",
		"2001:db8:1:2:aaaa:bbbb:cccc:dddd": "2001:db8:1:2::/64",
	} {
		if got, err := Network(in); err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", in, got, err, want)
		}
	}
}

func TestM707ApplyLiftsEachBanOnTheNodeAndInTheKernel(t *testing.T) {
	node, kernel := &fakeNode{}, &fakeKernel{}
	p := Payload{SiteID: 7, IPs: []string{"203.0.113.9", "2001:db8:1:2:aaaa:bbbb:cccc:dddd"}}
	if err := Apply(context.Background(), node, kernel, p); err != nil {
		t.Fatal(err)
	}
	if strings.Join(node.lifted, ",") != "7/203.0.113.9,7/2001:db8:1:2:aaaa:bbbb:cccc:dddd" ||
		strings.Join(kernel.removed, ",") != "203.0.113.9,2001:db8:1:2::/64" {
		t.Fatalf("node %v kernel %v", node.lifted, kernel.removed)
	}
	if err := Apply(context.Background(), node, nil, p); err != nil {
		t.Fatal("a host without kernel sets only lifts the node's table")
	}
}

func TestM707ApplyKeepsGoingAfterAFailureAndReportsIt(t *testing.T) {
	node, kernel := &fakeNode{fail: map[string]bool{"203.0.113.9": true}}, &fakeKernel{}
	err := Apply(context.Background(), node, kernel, Payload{SiteID: 7, IPs: []string{"203.0.113.9", "203.0.113.10"}})
	if err == nil || len(kernel.removed) != 1 || kernel.removed[0] != "203.0.113.10" {
		t.Fatalf("err %v removed %v", err, kernel.removed)
	}
}
