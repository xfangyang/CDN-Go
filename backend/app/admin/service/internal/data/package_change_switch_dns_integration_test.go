//go:build integration

package data

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsaccount"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/pkg/dnsprovider"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// U-090: both values of one native record set and the DEFAULT fallback
// need current proof, even if a different line uses the same IP.
func TestM512SwitchExposedNativeRecordSets(t *testing.T) {
	members := []biz.LineMember{
		{NodeID: 1, IP: "192.0.2.1", DNSLine: "CN_TELECOM", Role: "PRIMARY", Weight: 1, Enabled: true, Available: true, BackupDefault: true},
		{NodeID: 2, IP: "192.0.2.2", DNSLine: "CN_TELECOM", Role: "PRIMARY", Weight: 1, Enabled: true, Available: true, BackupDefault: true},
	}
	values := []string{"192.0.2.2", "192.0.2.1"}
	records := []dnsprovider.Record{
		{Type: "A", Line: "CN_TELECOM", Values: values},
		{Type: "A", Line: "DEFAULT", Values: values},
	}
	evidence := map[uint64]packageSwitchNodeEvidence{1: {Applied: true, Online: true}, 2: {Applied: true}}
	_, ready, err := packageSwitchExposedIPs(records, members, evidence)
	require.NoError(t, err)
	require.False(t, ready)
	evidence[2] = packageSwitchNodeEvidence{Applied: true, Online: true}
	ips, ready, err := packageSwitchExposedIPs(records, members, evidence)
	require.NoError(t, err)
	require.True(t, ready)
	require.Equal(t, []string{"192.0.2.1", "192.0.2.2"}, ips)
	records[1].Values = []string{"192.0.2.99"}
	_, ready, err = packageSwitchExposedIPs(records, members, evidence)
	require.NoError(t, err)
	require.False(t, ready)
}

// U-090: absence by name only must not release an owned ID still in the zone.
func TestM512SwitchPriorAliasAbsentByNameAndID(t *testing.T) {
	store := &m402Provider{rows: map[string]dnsprovider.Record{
		"prior": {ID: "prior", ZoneID: "zone-1", Name: "moved.example.co.uk", Type: "CNAME"},
	}}
	native := &m402AccountProvider{store: store, config: dnsprovider.Config{Provider: "cloudflare"}}
	zone := dnsprovider.Zone{Provider: "cloudflare", ID: "zone-1", Name: "example.co.uk"}
	sold := &ent.UserPackage{CnameFqdn: "package.example.co.uk"}
	change := &ent.PackageChange{OldLineFqdn: "old.example.co.uk"}
	row := &ent.DNSRecordState{ProviderRecordID: "prior"}
	_, err := packageSwitchPriorCNAME(t.Context(), native, zone, sold, change, row)
	require.Error(t, err)
	delete(store.rows, "prior")
	prior, err := packageSwitchPriorCNAME(t.Context(), native, zone, sold, change, row)
	require.NoError(t, err)
	require.Nil(t, prior)
}

// R-PKG-20 / U-090: a timed-out switch waits for every exposed address,
// rechecks liveness at the native effect, and retains the old side for the
// exact prior TTL counted from confirmed readback.
func TestM512PostgresSwitchNativeEffectAndPriorTTL(t *testing.T) {
	f := newM506(t)
	next, extra := f.nodes[1], f.nodes[2]
	f.backup = m512ConfigGroup(t, f, f.backup, m403Input(next, "DEFAULT", false), m403Input(extra, "DEFAULT", false))
	require.NoError(t, f.c.DNSAccount.Update().Where(dnsaccount.IDEQ(f.dns.account.Id)).SetTTL(1200).Exec(f.ctx))
	bought, _ := m511Start(t, f, "0", "")
	pkg := f.c.UserPackage.GetX(f.ctx, bought.Term.UserPackageId)
	f.publish(t, pkg)
	old := f.cname(t, pkg)
	require.NotEmpty(t, old.ProviderRecordID)
	readAlias := func() dnsprovider.Record {
		t.Helper()
		f.dns.provider.mu.Lock()
		defer f.dns.provider.mu.Unlock()
		return f.dns.provider.rows[old.ProviderRecordID]
	}
	require.Equal(t, []string{pkg.LineFqdn}, readAlias().Values)
	require.EqualValues(t, 1200, readAlias().TTL)
	change := m512PrimaryChange(t, f, pkg.ID)
	require.Equal(t, packagechange.ModePRIMARY, change.Mode)

	publishing := func(group uint64, want bool) {
		t.Helper()
		roots, err := f.lines.References.PublishingRoots(f.ctx, f.c, group)
		require.NoError(t, err)
		if want {
			require.Contains(t, roots, pkg.RootDomainID)
		} else {
			require.NotContains(t, roots, pkg.RootDomainID)
		}
	}
	publishing(change.OldLineGroupID, true)
	publishing(change.NewLineGroupID, false)
	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, private)
	for _, member := range []*ent.Node{next, extra} {
		m509RegisterMonitorNode(t, f.ctx, configs, member)
	}
	markOnline := func(id uint64, online bool) {
		t.Helper()
		require.NoError(t, f.c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(id)).
			SetOnline(online).SetLastHeartbeatAt(f.dns.now).Exec(f.ctx))
	}
	apply := func(member *ent.Node) {
		t.Helper()
		generation := f.c.ConfigState.Query().Where(configstate.NodeIDEQ(member.ID)).OnlyX(f.ctx).RequestedGeneration
		m509StageMonitorConfig(t, f.ctx, configs, member, generation, pkg, pkg.UserID)
		require.NoError(t, configs.Result(f.ctx, member.ID, &agentpb.ConfigResultRequest{Version: generation, Status: "APPLIED"}))
		markOnline(member.ID, true)
	}
	state := func() packageSwitchState {
		t.Helper()
		value, err := readPackageSwitchState(f.c.PackageChange.GetX(f.ctx, change.ID))
		require.NoError(t, err)
		return value
	}
	run := func() error {
		t.Helper()
		at := f.c.Outbox.GetX(f.ctx, change.SwitchJobID).NextAttemptAt
		if at.After(f.dns.now) {
			f.dns.now = at
		}
		return m512SwitchStep(t, f, change.SwitchJobID)
	}
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	f.dns.now = state().PublishStartedAt.Add(packageSwitchPublishWait)
	apply(next)
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	require.True(t, state().TimedOut)
	require.Equal(t, packageSwitchDNS, state().Phase)
	publishing(change.NewLineGroupID, true)
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	f.drain(t)
	require.Equal(t, "PACKAGE_SWITCH_A_NOT_READY", kerrors.Reason(run()))
	require.Zero(t, state().DNS.Generation)
	require.Equal(t, []string{change.OldLineFqdn}, readAlias().Values)

	f.dns.now = f.c.Outbox.GetX(f.ctx, change.SwitchJobID).NextAttemptAt
	apply(extra)
	markOnline(next.ID, true)
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	require.NotZero(t, state().DNS.Generation)
	markOnline(extra.ID, false)
	job := f.dns.claim(t)
	var wait *biz.TaskDeferred
	require.ErrorAs(t, f.dns.run(t, job), &wait)
	require.Equal(t, "PACKAGE_SWITCH_A_NOT_READY", wait.Reason)
	require.Equal(t, []string{change.OldLineFqdn}, readAlias().Values)
	// A terminal attempt of the exact alias leaves the old DNS record in
	// place. Administrator recovery must obtain new evidence and requeue it.
	previous := state().DNS.Generation
	require.NoError(t, f.c.Outbox.UpdateOneID(job.ID).SetStatus(outbox.StatusFAILED).Exec(f.ctx))
	require.NoError(t, f.c.Outbox.UpdateOneID(change.SwitchJobID).SetStatus(outbox.StatusFAILED).Exec(f.ctx))
	require.NoError(t, f.c.PackageChange.UpdateOneID(change.ID).SetStatus(packagechange.StatusFAILED).
		SetLastError("PACKAGE_SWITCH_RETRY_DEADLINE").Exec(f.ctx))
	orderID := change.OrderID
	change, err = f.repo.RetryPackageSwitch(f.ctx, pkg.ID, change.ID, f.admin)
	require.NoError(t, err)
	require.Equal(t, orderID, change.OrderID)
	require.Zero(t, state().DNS.Generation)
	apply(next)
	apply(extra)
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	require.Greater(t, state().DNS.Generation, previous)
	f.drain(t)
	require.Equal(t, []string{change.NewLineFqdn}, readAlias().Values)
	require.ElementsMatch(t, []string{next.MainIP, extra.MainIP}, state().DNS.ExposedIPs)
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	proof := state()
	require.Equal(t, packageSwitchDraining, proof.Phase)
	require.EqualValues(t, 1200, proof.DNS.PriorTTLSeconds)
	require.Equal(t, proof.DNS.ReadbackAt.Add(20*time.Minute), proof.DrainUntil)
	f.dns.now = proof.DrainUntil.Add(-time.Second)
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	require.Equal(t, packageSwitchDraining, state().Phase)
	publishing(change.OldLineGroupID, true)
	f.dns.now = proof.DrainUntil
	require.ErrorAs(t, run(), new(*biz.TaskDeferred))
	require.Equal(t, packageSwitchWithdrawing, state().Phase)
	publishing(change.OldLineGroupID, false)
	publishing(change.NewLineGroupID, true)
}
