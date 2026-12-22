package biz

import (
	"slices"
	"testing"

	"cdn-go/pkg/dnsprovider"
	"github.com/stretchr/testify/require"
)

func lineMember(id uint64, line, role string) LineMember {
	return LineMember{NodeID: id, IP: "192.0.2." + map[uint64]string{1: "1", 2: "2", 3: "3", 4: "4"}[id], DNSLine: line, Role: role, Weight: 1, Enabled: true, Available: true}
}

func TestM403ResolveLabelRLINE01(t *testing.T) {
	a, e := ResolveLabel("")
	require.NoError(t, e)
	require.Regexp(t, `^[a-z0-9]{12}$`, a)
	b, e := ResolveLabel("")
	require.NoError(t, e)
	require.NotEqual(t, a, b)
	for _, raw := range []string{"a.b", "-x", "x-", "bad_label", "中文", "https://a", string(make([]byte, 64))} {
		_, e := ResolveLabel(raw)
		require.Error(t, e, raw)
	}
	b, e = ResolveLabel(" Custom-Label ")
	require.NoError(t, e)
	require.Equal(t, "custom-label", b)
}

func TestM403PrimaryBackupAndFallbackRLINE0203(t *testing.T) {
	main, backup := lineMember(1, "DEFAULT", "PRIMARY"), lineMember(2, "DEFAULT", "BACKUP")
	other := lineMember(3, "CN_TELECOM", "BACKUP")
	other.BackupDefault = true
	rows := []LineMember{main, backup, other}
	selected, e := SelectedLineIPs(rows)
	require.NoError(t, e)
	require.Equal(t, []LineMember{main}, selected["DEFAULT"])
	require.Equal(t, []LineMember{other}, selected["CN_TELECOM"])
	rows[0].Available = false
	selected, e = SelectedLineIPs(rows)
	require.NoError(t, e)
	require.Equal(t, []LineMember{backup}, selected["DEFAULT"])
	rows[1].Available = false
	selected, e = SelectedLineIPs(rows)
	require.NoError(t, e)
	require.Len(t, selected["DEFAULT"], 1)
	require.Equal(t, other.IP, selected["DEFAULT"][0].IP)
	rows[0].Available = true
	selected, e = SelectedLineIPs(rows)
	require.NoError(t, e)
	require.Equal(t, []LineMember{main}, selected["DEFAULT"])
	rows[2].Enabled = false
	rows[0].Available = false
	selected, e = SelectedLineIPs(rows)
	require.NoError(t, e)
	require.Empty(t, selected)
}

func TestM403FallbackWeightU059(t *testing.T) {
	a := lineMember(1, "CN_TELECOM", "PRIMARY")
	a.BackupDefault, a.Weight = true, 10
	b := a
	b.DNSLine = "CN_UNICOM"
	selected, e := SelectedLineIPs([]LineMember{a, b})
	require.NoError(t, e)
	require.Len(t, selected["DEFAULT"], 1)
	require.Equal(t, uint32(10), selected["DEFAULT"][0].Weight)
	b.Weight = 80
	for _, available := range []bool{true, false} {
		b.Available = available
		require.Error(t, ValidateLineMembers([]LineMember{a, b}))
		_, e = SelectedLineIPs([]LineMember{a, b})
		require.Error(t, e)
	}
	b.BackupDefault = false
	require.NoError(t, ValidateLineMembers([]LineMember{a, b}))
	b.BackupDefault, b.Enabled = true, false
	require.NoError(t, ValidateLineMembers([]LineMember{a, b}))
	b.Enabled = true
	require.Error(t, ValidateLineMembers([]LineMember{a, b}))
	require.Error(t, ValidateLineMembers([]LineMember{a, a}))
}

func TestM403ProviderProjectionRLINE0405U058U060(t *testing.T) {
	members := []LineMember{lineMember(1, "DEFAULT", "PRIMARY"), lineMember(2, "DEFAULT", "PRIMARY")}
	got, e := LineDNSDesired(1, "label", members, nil)
	require.NoError(t, e)
	require.Empty(t, got, "U-058 unbound configuration must not produce DNS intent")
	cf := LineTarget{RootDomainID: 1, Zone: dnsprovider.Zone{Provider: "cloudflare", ID: "zone-1", Name: "one.example.test"}, TTL: 300, Lines: []dnsprovider.Line{{Code: "DEFAULT"}}}
	weighted := cf
	weighted.RootDomainID, weighted.Zone = 2, dnsprovider.Zone{Provider: "aliyun", ID: "zone-2", Name: "two.example.test"}
	weighted.Capabilities.Weights = true
	got, e = LineDNSDesired(1, "label", members, []LineTarget{cf, weighted})
	require.NoError(t, e)
	require.Len(t, got, 4)
	for _, d := range got {
		require.Len(t, d.Record.Values, 1)
		if d.RootDomainID == 1 {
			require.Nil(t, d.Record.Weight)
		} else {
			require.NotNil(t, d.Record.Weight)
			require.Equal(t, int64(1), *d.Record.Weight)
		}
	}
	reversed := slices.Clone(members)
	slices.Reverse(reversed)
	other, e := LineDNSDesired(1, "label", reversed, []LineTarget{weighted, cf})
	require.NoError(t, e)
	require.Equal(t, got, other, "R-LINE-05 deterministic across target/member order")
	members[0].Weight, members[0].Enabled, members[0].Available = 80, false, false
	require.Error(t, ValidateLineTarget(members, cf), "U-060 cannot hide unsupported weight behind disabled/health filters")
	require.NoError(t, ValidateLineTarget(members, weighted))
	_, e = LineDNSDesired(1, "label", members, []LineTarget{weighted, cf})
	require.Error(t, e)
	members[0].Weight, members[0].DNSLine = 1, "CN_TELECOM"
	require.Error(t, ValidateLineTarget(members, cf))
	weighted.Lines = append(weighted.Lines, dnsprovider.Line{Code: "CN_TELECOM"})
	require.NoError(t, ValidateLineTarget(members, weighted))
}

func TestM403InvalidMemberRLINE(t *testing.T) {
	base := lineMember(1, "DEFAULT", "PRIMARY")
	mutations := []func(*LineMember){
		func(m *LineMember) { m.Weight = 0 }, func(m *LineMember) { m.Weight = 101 },
		func(m *LineMember) { m.NodeID = 0 }, func(m *LineMember) { m.NodeIPID = ^uint64(0) },
		func(m *LineMember) { m.DNSLine = "UNKNOWN" }, func(m *LineMember) { m.IP = "::1" },
		func(m *LineMember) { m.Role = "UNKNOWN" },
	}
	for i, mutate := range mutations {
		m := base
		mutate(&m)
		require.Error(t, ValidateLineMembers([]LineMember{m}), i)
	}
}

func TestM403FrozenMemberChangesU061(t *testing.T) {
	a, b := lineMember(1, "DEFAULT", "PRIMARY"), lineMember(2, "DEFAULT", "PRIMARY")
	before := []LineMember{a, b}
	frozen := map[uint64]bool{1: true}
	other := b
	other.Weight = 80
	unchanged := a
	unchanged.Available = false
	unchanged.Revision = 9
	unchanged.ID = 10
	require.NoError(t, ValidateFrozenLineChanges(before, []LineMember{unchanged, other}, frozen))
	require.Error(t, ValidateFrozenLineChanges(before, []LineMember{b}, frozen))
	require.Error(t, ValidateFrozenLineChanges(nil, []LineMember{a}, frozen))
	for _, change := range []func(*LineMember){func(m *LineMember) { m.Weight = 2 }, func(m *LineMember) { m.Enabled = false }, func(m *LineMember) { m.BackupDefault = true }, func(m *LineMember) { m.Role = "BACKUP" }, func(m *LineMember) { m.DNSLine = "CN_TELECOM" }} {
		next := a
		change(&next)
		require.Error(t, ValidateFrozenLineChanges(before, []LineMember{next, b}, frozen))
	}
	require.NoError(t, ValidateFrozenLineChanges(before, nil, map[uint64]bool{}), "consumed snapshot does not freeze an enabled node forever")
}

// R-LINE-05 / U-110: a lone record on a line carries no weight where the provider
// only enables weights for groups; two or more records keep their weights.
func TestM403LoneRecordOmitsGroupWeightU110(t *testing.T) {
	a, b, alone := lineMember(1, "DEFAULT", "PRIMARY"), lineMember(2, "DEFAULT", "PRIMARY"), lineMember(3, "CN_TELECOM", "PRIMARY")
	a.Weight, b.Weight, alone.Weight = 30, 70, 50
	target := LineTarget{RootDomainID: 1, Zone: dnsprovider.Zone{Provider: "aliyun", ID: "zone", Name: "one.example.test"}, TTL: 600,
		Capabilities: dnsprovider.Capabilities{Weights: true, WeightRequiresGroupEnabled: true},
		Lines:        []dnsprovider.Line{{Code: "DEFAULT"}, {Code: "CN_TELECOM"}}}
	weights := func(members ...LineMember) map[string]*int64 {
		desired, err := LineDNSDesired(1, "label", members, []LineTarget{target})
		require.NoError(t, err)
		out := map[string]*int64{}
		for _, d := range desired {
			out[d.Record.Values[0]] = d.Record.Weight
		}
		return out
	}
	got := weights(a, b, alone)
	require.Equal(t, int64(30), *got[a.IP])
	require.Equal(t, int64(70), *got[b.IP])
	require.Nil(t, got[alone.IP])
	require.Nil(t, weights(a)[a.IP])

	// Other providers accept a weight on a lone record and keep receiving it.
	target.Capabilities.WeightRequiresGroupEnabled = false
	require.Equal(t, int64(30), *weights(a)[a.IP])
}
