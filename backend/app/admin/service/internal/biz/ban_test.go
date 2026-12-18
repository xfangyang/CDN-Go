package biz

import (
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
)

var banNow = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

func TestM707BanNetworkCoversIPv6ByItsSlash64(t *testing.T) { // R-CC-02
	for in, want := range map[string]string{
		"203.0.113.9":                      "203.0.113.9",
		"::ffff:203.0.113.9":               "203.0.113.9",
		"2001:db8:1:2:aaaa:bbbb:cccc:dddd": "2001:db8:1:2::/64",
	} {
		if got, err := BanNetwork(in); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "203.0.113.0/24", "fe80::1%eth0"} {
		if _, err := BanNetwork(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestM707NormalizeBanEventChecksAndDerivesTheNetwork(t *testing.T) { // §9.12
	good := &agentpb.BanEvent{Ip: "2001:db8:1:2:aaaa:bbbb:cccc:dddd", Network: "1.1.1.1", Site: "7", RuleRef: "r1", Seconds: 600, BannedAt: banNow.Add(-time.Minute).Unix()}
	in, ok := NormalizeBanEvent(good, banNow)
	if !ok || in.Network != "2001:db8:1:2::/64" || in.SiteID != 7 || in.Reason != BanReasonCC {
		t.Fatalf("%+v %v: the network comes from the address, not from the node", in, ok)
	}
	if want := banNow.Add(-time.Minute).Add(600 * time.Second); !in.ExpiresAt().Equal(want) {
		t.Fatalf("expires %v, want %v", in.ExpiresAt(), want)
	}
	future := &agentpb.BanEvent{Ip: "203.0.113.9", Site: "7", Seconds: 60, BannedAt: banNow.Add(time.Hour).Unix()}
	if in, ok = NormalizeBanEvent(future, banNow); !ok || !in.BannedAt.Equal(banNow) {
		t.Fatal("a time in the future is moved to now")
	}
	if in, ok = NormalizeBanEvent(&agentpb.BanEvent{Ip: "203.0.113.9", Seconds: 60, Reason: "WAF"}, banNow); !ok || in.SiteID != 0 || in.Reason != "WAF" {
		t.Fatalf("%+v %v", in, ok)
	}
	for name, e := range map[string]*agentpb.BanEvent{
		"nil":          nil,
		"no seconds":   {Ip: "203.0.113.9"},
		"too long":     {Ip: "203.0.113.9", Seconds: MaxBanSeconds + 1},
		"bad address":  {Ip: "nope", Seconds: 60},
		"range":        {Ip: "203.0.113.0/24", Seconds: 60},
		"bad site":     {Ip: "203.0.113.9", Seconds: 60, Site: "x"},
		"zero site":    {Ip: "203.0.113.9", Seconds: 60, Site: "0"},
		"bad reason":   {Ip: "203.0.113.9", Seconds: 60, Reason: "OTHER"},
		"long rule id": {Ip: "203.0.113.9", Seconds: 60, RuleRef: string(make([]byte, 65))},
	} {
		if _, ok := NormalizeBanEvent(e, banNow); ok {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestM707BanStateSeparatesCurrentFromHistory(t *testing.T) { // 当前拉黑 / 历史拉黑
	lifted := banNow.Add(-time.Minute)
	for _, c := range []struct {
		unbanned *time.Time
		expires  time.Time
		want     string
	}{
		{nil, banNow.Add(time.Second), "ACTIVE"},
		{nil, banNow, "EXPIRED"},
		{&lifted, banNow.Add(time.Hour), "LIFTED"},
	} {
		if got := BanState(c.unbanned, c.expires, banNow); got != c.want {
			t.Errorf("%v: %s, want %s", c, got, c.want)
		}
	}
}

func TestM707MergeNodeIDsKeepsASortedSetAndChunkSplitsEvenly(t *testing.T) {
	got := MergeNodeIDs(MergeNodeIDs([]uint64{5}, 2), 5)
	if len(got) != 2 || got[0] != 2 || got[1] != 5 {
		t.Fatalf("%v", got)
	}
	parts := ChunkStrings([]string{"a", "b", "c", "d", "e"}, 2)
	if len(parts) != 3 || len(parts[2]) != 1 || ChunkStrings(nil, 2) != nil {
		t.Fatalf("%v", parts)
	}
	if UnblockNodeKey(3, 4, 0) == UnblockNodeKey(3, 4, 1) || UnblockNodeKey(3, 4, 0) == UnblockNodeKey(3, 5, 0) {
		t.Fatal("each node and part has its own key")
	}
}

func TestM707BanDaysFillsEveryDayOfTheRange(t *testing.T) {
	times := []time.Time{banNow, banNow.Add(-time.Hour), banNow.AddDate(0, 0, -2), banNow.AddDate(0, 0, -9)}
	days := BanDays(banNow, 3, times)
	if len(days) != 3 || days[0].Date != "2026-12-16" || days[2].Date != "2026-12-18" ||
		days[0].Count != 1 || days[1].Count != 0 || days[2].Count != 2 {
		t.Fatalf("%+v: a day out of range is not counted", days)
	}
	if BanStatsRange(0) != 7 || BanStatsRange(500) != BanStatsDays || BanStatsRange(14) != 14 {
		t.Fatal("range")
	}
}

// M7-09: the automatic ban of the WAF is reported by the node as a CC-style ban with the rule
// reference waf:auto; the master files it under the WAF reason. R-WAF-03
func TestM709WAFAutoBanIsFiledUnderTheWAFReason(t *testing.T) {
	event := &agentpb.BanEvent{Ip: "203.0.113.9", Network: "203.0.113.9", Site: "7", RuleRef: "waf:auto", Seconds: 600, BannedAt: banNow.Unix()}
	in, ok := NormalizeBanEvent(event, banNow)
	if !ok || in.Reason != BanReasonWAF || in.RuleRef != "waf:auto" {
		t.Fatalf("waf auto ban: %+v %v", in, ok)
	}
	event.RuleRef = "x12"
	if in, ok = NormalizeBanEvent(event, banNow); !ok || in.Reason != BanReasonCC {
		t.Fatalf("a CC rule stays CC: %+v", in)
	}
}
