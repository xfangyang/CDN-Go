//go:build integration

package data

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// Use the normal quote and settlement path with a controlled publication
// driver. The test then advances configuration phases and agent receipts.
type m512ConfigSwitch struct{}

func (m512ConfigSwitch) BeginTx(ctx context.Context, tx *ent.Tx, change *ent.PackageChange) error {
	state := packageSwitchState{Phase: packageSwitchPublishing, PublishStartedAt: change.CreatedAt}
	if err := refreshPackageSwitchConfigTx(ctx, tx, change, &state, change.CreatedAt); err != nil {
		return err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return tx.PackageChange.UpdateOne(change).SetSwitchGeneration(1).SetSwitchStateJSON(raw).Exec(ctx)
}

func m512ConfigGroup(t *testing.T, f *m506Fixture, group *pb.LineGroup, members ...*pb.LineMemberInput) *pb.LineGroup {
	t.Helper()
	current, err := f.lines.Get(f.ctx, group.Id)
	require.NoError(t, err)
	result, err := f.lines.SaveMembers(f.ctx, &pb.SaveLineMembersRequest{Id: group.Id, Revision: current.Revision, Members: members})
	require.NoError(t, err)
	return result.Group
}

func m512BuildSwitchConfigs(t *testing.T, f *m506Fixture, configs *NodeConfigRepo) {
	t.Helper()
	f.dns.now = f.dns.now.Add(2 * time.Second)
	for range 64 {
		require.NoError(t, configs.Merge(f.ctx))
		job, err := configs.System.ClaimTask(f.ctx, f.dns.now, []string{biz.ConfigBuildTask})
		require.NoError(t, err)
		if job == nil {
			if !f.c.ChangeOutbox.Query().Where(changeoutbox.MergedAtIsNil()).ExistX(f.ctx) {
				return
			}
			f.dns.now = f.dns.now.Add(2 * time.Second)
			continue
		}
		raw, err := configs.System.LoadTaskPayload(f.ctx, job)
		require.NoError(t, err)
		var input biz.ConfigBuildInput
		require.NoError(t, json.Unmarshal(raw, &input))
		clear(raw)
		_, err = configs.Build(f.ctx, job, input)
		require.NoError(t, err)
		require.NoError(t, configs.System.FinishTask(f.ctx, job, f.dns.now, nil, ""))
	}
	t.Fatal("configuration builds did not converge")
}

func m512ReadSwitchConfig(t *testing.T, f *m506Fixture, configs *NodeConfigRepo, nodeID uint64, wantLimit uint32) uint64 {
	t.Helper()
	version, err := configs.DesiredVersion(f.ctx, nodeID)
	require.NoError(t, err)
	require.NotZero(t, version)
	file, err := configs.Download(f.ctx, nodeID, version)
	require.NoError(t, err)
	defer clear(file.Content)
	require.NoError(t, configbundle.Verify(configs.Signer.Public().(ed25519.PublicKey), file.Metadata, file.Content))
	bundle, err := configbundle.Decode(file.Content)
	require.NoError(t, err)
	if wantLimit == 0 {
		require.Empty(t, bundle.Sites)
	} else {
		require.Len(t, bundle.Sites, 1)
		site, err := configbundle.ParseV2Site(bundle.Sites[0])
		require.NoError(t, err)
		require.Equal(t, wantLimit, site.PackageConnectionLimit)
		require.Equal(t, []string{"USER"}, site.DisableReasons)
	}
	return version
}

// R-PKG-20 / U-091: signed snapshots retain the old side with a zero new pool,
// use the larger share on shared nodes and withdraw only the old-only side.
// R-CFG-03: stale receipts and heartbeat claims do not satisfy the barrier.
func TestM512PostgresPackageSwitchSignedConfigAndReceipt(t *testing.T) {
	f := newM506(t)
	old, next, shared := f.nodes[0], f.nodes[1], f.nodes[2]
	extra, err := f.c.Node.Create().SetName("TEST ONLY M512 additional node").SetAreaID(next.AreaID).
		SetMainIP("192.0.2.4").SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(f.ctx)
	require.NoError(t, err)
	transient, err := f.c.Node.Create().SetName("TEST ONLY M512 transient node").SetAreaID(old.AreaID).
		SetMainIP("192.0.2.5").SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(f.ctx)
	require.NoError(t, err)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).ClearBackupLineGroupID().Exec(f.ctx))
	f.save(t, m403Input(old, "DEFAULT", false), m403Input(shared, "DEFAULT", false))
	disabledNext, disabledShared := m403Input(next, "DEFAULT", false), m403Input(shared, "DEFAULT", false)
	disabledNext.Enabled, disabledShared.Enabled = trans.Ptr(false), trans.Ptr(false)
	f.backup = m512ConfigGroup(t, f, f.backup, disabledNext, disabledShared)
	bought, _ := m511Start(t, f, "0", "")
	pkg := f.c.UserPackage.GetX(f.ctx, bought.Term.UserPackageId)
	target := m511Plan(t, f, "TEST ONLY M512 new primary", "0", f.backup.Id, nil, 0)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(target.Id).SetConnectionLimit(5).Exec(f.ctx))

	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, key)
	configs.Sources = append(configs.Sources, m507PackageHTTPSiteSource{repo: f.repo, pkg: pkg, now: configs.Store.Now})
	for _, n := range append(f.nodes, extra, transient) {
		m509RegisterMonitorNode(t, f.ctx, configs, n)
		require.NoError(t, f.c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(n.ID)).
			SetCapabilities([]string{configbundle.L2Capability, configbundle.PackageConnectionLimitCapability}).Exec(f.ctx))
	}
	m512BuildSwitchConfigs(t, f, configs)
	staleVersion := m512ReadSwitchConfig(t, f, configs, next.ID, 0)

	repo := NewPackageChangeRepo(f.purchase, nil, m512ConfigSwitch{})
	preview := m511Preview(t, f, repo, m511Customer, pkg.ID, target.Id, false)
	result, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	change := f.c.PackageChange.GetX(f.ctx, result.Change.ID)
	state, err := readPackageSwitchState(change)
	require.NoError(t, err)
	require.ElementsMatch(t, []uint64{old.ID, shared.ID}, state.Config.OldNodes)
	require.Len(t, state.Config.Required, 2)
	require.NotZero(t, state.Config.Required[next.ID])
	require.NotZero(t, state.Config.Required[shared.ID])
	m512BuildSwitchConfigs(t, f, configs)
	m512ReadSwitchConfig(t, f, configs, old.ID, 3)
	m512ReadSwitchConfig(t, f, configs, shared.ID, 3)
	version := m512ReadSwitchConfig(t, f, configs, next.ID, 0)
	require.Greater(t, version, staleVersion)
	require.NoError(t, f.c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(next.ID)).
		SetOnline(true).SetLastHeartbeatAt(f.dns.now).SetReportedAppliedVersion(version).Exec(f.ctx))
	checkEvidence := func(required map[uint64]uint64, id uint64, now time.Time, want packageSwitchNodeEvidence) {
		t.Helper()
		got, err := packageSwitchResults(f.ctx, f.c, required, now)
		require.NoError(t, err)
		require.Equal(t, want, got[id])
	}
	require.NoError(t, configs.Result(f.ctx, next.ID, &agentpb.ConfigResultRequest{Version: staleVersion, Status: "APPLIED"}))
	checkEvidence(state.Config.Required, next.ID, f.dns.now, packageSwitchNodeEvidence{Online: true})
	require.NoError(t, configs.Result(f.ctx, next.ID, &agentpb.ConfigResultRequest{Version: version, Status: "APPLIED"}))
	checkEvidence(state.Config.Required, next.ID, f.dns.now, packageSwitchNodeEvidence{Online: true, Applied: true})
	checkEvidence(state.Config.Required, next.ID, f.dns.now.Add(61*time.Second), packageSwitchNodeEvidence{Applied: true})

	f.backup = m512ConfigGroup(t, f, f.backup, m403Input(next, "DEFAULT", false), m403Input(shared, "DEFAULT", false), m403Input(extra, "DEFAULT", false))
	originalFloor := state.Config.Required[next.ID]
	require.NoError(t, configs.Store.transaction(f.ctx, func(ctx context.Context, tx *ent.Tx) error {
		if err := refreshPackageSwitchConfigTx(ctx, tx, change, &state, f.dns.now); err != nil {
			return err
		}
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		return tx.PackageChange.UpdateOne(change).SetSwitchStateJSON(raw).Exec(ctx)
	}))
	require.Equal(t, originalFloor, state.Config.Required[next.ID])
	require.Greater(t, state.Config.Required[extra.ID], originalFloor)
	checkEvidence(state.Config.Required, next.ID, f.dns.now, packageSwitchNodeEvidence{Online: true})
	m512BuildSwitchConfigs(t, f, configs)
	m512ReadSwitchConfig(t, f, configs, next.ID, 2)
	m512ReadSwitchConfig(t, f, configs, shared.ID, 3)
	m512ReadSwitchConfig(t, f, configs, extra.ID, 2)

	// Both inventory edits happen during the same DNS drain and without a
	// worker refresh. The transient old-only recipient must remain covered.
	state.Phase = packageSwitchDraining
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	require.NoError(t, f.c.PackageChange.UpdateOne(change).SetStatus(packagechange.StatusDRAINING).SetSwitchStateJSON(raw).Exec(f.ctx))
	f.save(t, m403Input(old, "DEFAULT", false), m403Input(shared, "DEFAULT", false), m403Input(transient, "DEFAULT", false))
	f.save(t, m403Input(shared, "DEFAULT", false))
	change = f.c.PackageChange.GetX(f.ctx, change.ID)
	state, err = readPackageSwitchState(change)
	require.NoError(t, err)
	require.Contains(t, state.Config.OldNodes, transient.ID)
	require.Contains(t, state.Config.AllNodes, transient.ID)
	m512BuildSwitchConfigs(t, f, configs)
	oldVersion := m512ReadSwitchConfig(t, f, configs, old.ID, 5)
	m512ReadSwitchConfig(t, f, configs, shared.ID, 5)
	m512ReadSwitchConfig(t, f, configs, transient.ID, 5)
	require.NoError(t, configs.Result(f.ctx, old.ID, &agentpb.ConfigResultRequest{Version: oldVersion, Status: "APPLIED"}))
	owners := map[uint64]uint64{pkg.ID: pkg.UserID}
	allowed, err := packageActivityPlacements(f.ctx, f.c, old.ID, []uint64{pkg.ID}, owners, f.dns.now)
	require.NoError(t, err)
	require.True(t, allowed[pkg.ID], "an old retained node without a line member can still serve visitors")

	state.Phase = packageSwitchWithdrawing
	require.NoError(t, configs.Store.transaction(f.ctx, func(ctx context.Context, tx *ent.Tx) error {
		if err := withdrawPackageSwitchConfigTx(ctx, tx, change, &state, false, f.dns.now); err != nil {
			return err
		}
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		return tx.PackageChange.UpdateOne(change).SetStatus(packagechange.StatusDRAINING).SetSwitchStateJSON(raw).Exec(ctx)
	}))
	require.Len(t, state.Withdrawal, 2)
	require.NotZero(t, state.Withdrawal[old.ID])
	require.NotZero(t, state.Withdrawal[transient.ID])
	require.NotContains(t, state.Withdrawal, shared.ID)
	placed, reasons, err := UserPackageConfig(f.ctx, f.c, old.ID, pkg.ID, uint32(pkg.UserID), nil, pkg.ExpiresAt)
	require.NoError(t, err)
	require.True(t, placed)
	require.Equal(t, []string{"PACKAGE_EXPIRED"}, reasons)
	allowed, err = packageActivityPlacements(f.ctx, f.c, old.ID, []uint64{pkg.ID}, owners, f.dns.now)
	require.NoError(t, err)
	require.False(t, allowed[pkg.ID])
	m512BuildSwitchConfigs(t, f, configs)
	m512ReadSwitchConfig(t, f, configs, transient.ID, 0)
	version = m512ReadSwitchConfig(t, f, configs, old.ID, 0)
	require.NoError(t, configs.Result(f.ctx, old.ID, &agentpb.ConfigResultRequest{Version: version, Status: "FAILED",
		ErrorCode: "RELOAD_FAILED", RollbackVersion: oldVersion}))
	checkEvidence(state.Withdrawal, old.ID, f.dns.now, packageSwitchNodeEvidence{Failed: true})
	require.NoError(t, configs.RetryPublication(f.ctx, old.ID))
	m512BuildSwitchConfigs(t, f, configs)
	version = m512ReadSwitchConfig(t, f, configs, old.ID, 0)
	require.NoError(t, configs.Result(f.ctx, old.ID, &agentpb.ConfigResultRequest{Version: version, Status: "APPLIED"}))
	checkEvidence(state.Withdrawal, old.ID, f.dns.now, packageSwitchNodeEvidence{Applied: true})
}

// U-087/U-088: a backup-only wait gates the new backup; an expired renewal
// that must restore the CNAME also requires fresh evidence for the primary.
func TestM512PostgresBackupSwitchConfigTargets(t *testing.T) {
	f := newM506(t)
	target, err := f.lines.Create(f.ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{
		Name: trans.Ptr("TEST ONLY M512 new backup"), AreaId: f.group.AreaId,
	}})
	require.NoError(t, err)
	change := &ent.PackageChange{
		UserPackageID: 5121, Mode: packagechange.ModeBACKUP, OldLineGroupID: f.group.Id, NewLineGroupID: f.group.Id,
		OldBackupLineGroupID: &f.backup.Id, NewBackupLineGroupID: &target.Id,
	}
	state := packageSwitchState{Phase: packageSwitchPublishing}
	refresh := func() {
		t.Helper()
		require.NoError(t, f.dns.repo.Nodes.transaction(f.ctx, func(ctx context.Context, tx *ent.Tx) error {
			return refreshPackageSwitchConfigTx(ctx, tx, change, &state, f.dns.now)
		}))
	}
	refresh()
	require.NotNil(t, state.Config.Required)
	require.Empty(t, state.Config.Required)
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &state))
	require.NotNil(t, state.Config.Required)
	events := f.c.ChangeOutbox.Query().CountX(f.ctx)
	refresh()
	require.Equal(t, events, f.c.ChangeOutbox.Query().CountX(f.ctx))

	m512ConfigGroup(t, f, target, m403Input(f.nodes[2], "DEFAULT", false))
	refresh()
	require.Len(t, state.Config.Required, 1)
	backupFloor := state.Config.Required[f.nodes[2].ID]
	require.NotZero(t, backupFloor)
	state.RestoreCNAME, state.Config.Required = true, nil
	refresh()
	require.Len(t, state.Config.Required, 2)
	require.Greater(t, state.Config.Required[f.nodes[2].ID], backupFloor)
	require.Equal(t, state.Config.Required[f.nodes[2].ID], state.Config.Required[f.nodes[0].ID])
	require.ElementsMatch(t, []uint64{f.nodes[0].ID, f.nodes[1].ID, f.nodes[2].ID}, state.Config.AllNodes)
}
