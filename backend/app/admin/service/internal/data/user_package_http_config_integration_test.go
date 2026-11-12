//go:build integration

package data

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

type m507PackageHTTPSiteSource struct {
	repo *UserPackageRepo
	pkg  *ent.UserPackage
	now  func() time.Time
}

func (s m507PackageHTTPSiteSource) policy() configbundle.HTTPSitePolicy {
	return configbundle.HTTPSitePolicy{
		SitePolicy: configbundle.SitePolicy{ID: "1", UserID: strconv.FormatUint(s.pkg.UserID, 10),
			UserPackageID: strconv.FormatUint(s.pkg.ID, 10), Hosts: []string{"m507.test.invalid"},
			HTTPPorts: []int{80}, HTTPSPorts: []int{}, DisableReasons: []string{"USER"},
			LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4}},
		Origin: configbundle.OriginPolicy{Address: "192.0.2.250", Protocol: "HTTP",
			HTTPPort: 80, HTTPSPort: 443, HostMode: "REQUEST_HOST"},
		Cache: configbundle.CachePolicy{Rules: []configbundle.CacheRule{}},
	}
}

func (s m507PackageHTTPSiteSource) Snapshot(ctx context.Context, c *ent.Client, b *configbundle.Bundle) ([]string, error) {
	nodeID, err := agentproto.ParseID(b.Node.ID)
	if err != nil {
		return nil, err
	}
	site := s.policy()
	placed, err := s.repo.ProjectPackageHTTPSite(ctx, c, nodeID, &site, s.now())
	if err != nil || !placed {
		return nil, err
	}
	raw, err := json.Marshal(site)
	if err != nil {
		return nil, err
	}
	b.SchemaVersion = configbundle.L2SchemaVersion
	b.Node.L2Policy = &configbundle.L2NodePolicy{
		Context:   l2policy.Context{AreaID: b.Node.AreaID, Labels: []string{}},
		TrustedL1: []configbundle.L1Peer{},
	}
	b.Sites = append(b.Sites, raw)
	return nil, nil // The normal snapshot path derives the required capabilities.
}

// R-PKG-11/R-CFG-02/U-081: real PG inventory, a sold snapshot and lifecycle
// checkpoints feed the controlled site source and signed config publication.
func TestM507PostgresSignedHTTPPackageLimit(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	target, other := f.nodes[0], f.nodes[2]
	f.save(t, m403Input(target, "DEFAULT", false), m403Input(other, "DEFAULT", false))
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetConnectionLimit(5).Exec(ctx))
	pkg := f.open(t, 2101, time.Hour)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetConnectionLimit(99).Exec(ctx))
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetDisableReasons([]string{"ARREARS", "TRAFFIC_EXHAUSTED"}).Exec(ctx))
	f.publish(t, pkg)

	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, private)
	source := m507PackageHTTPSiteSource{repo: f.repo, pkg: pkg, now: configs.Store.Now}
	configs.Sources = append(configs.Sources, source)
	project := func(nodeID uint64, site *configbundle.HTTPSitePolicy) (bool, error) {
		t.Helper()
		var placed bool
		err := configs.Store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			var err error
			placed, err = f.repo.ProjectPackageHTTPSite(ctx, tx.Client(), nodeID, site, f.dns.now)
			return err
		})
		return placed, err
	}
	backup := source.policy()
	placed, err := project(f.nodes[1].ID, &backup)
	require.NoError(t, err)
	require.True(t, placed, "backup placement remains available for a later switch")
	require.EqualValues(t, 3, backup.PackageConnectionLimit)
	outsider := source.policy()
	outsider.UserID = "2102"
	placed, err = project(target.ID, &outsider)
	require.ErrorContains(t, err, "USER_PACKAGE_NOT_FOUND")
	require.False(t, placed)
	require.Equal(t, []string{"USER"}, outsider.DisableReasons)

	credential := bytes.Repeat([]byte{0x54}, 32) // Test-only fixture identity.
	defer clear(credential)
	sealed, err := f.dns.repo.System.secrets.Seal(biz.NodeAgentCredentialAAD(target.ID), credential)
	require.NoError(t, err)
	agent, err := f.c.NodeAgent.Create().SetNodeID(target.ID).SetInstallationID(uuid.NewString()).
		SetRegistrationRequestID(uuid.NewString()).SetCredentialHash(agentproto.CredentialHash(credential)).
		SetCredentialCiphertext(sealed).SetSupportedSchemaVersions([]uint32{1, 2}).
		SetCapabilities([]string{configbundle.L2Capability}).Save(ctx)
	require.NoError(t, err)

	claim := func() (*biz.TaskJob, biz.ConfigBuildInput) {
		t.Helper()
		for range 16 {
			f.dns.now = f.dns.now.Add(2 * time.Second)
			require.NoError(t, configs.Merge(ctx))
			job, err := configs.System.ClaimTask(ctx, f.dns.now, []string{biz.ConfigBuildTask})
			require.NoError(t, err)
			if job == nil {
				continue
			}
			raw, err := configs.System.LoadTaskPayload(ctx, job)
			require.NoError(t, err)
			var input biz.ConfigBuildInput
			require.NoError(t, json.Unmarshal(raw, &input))
			if input.NodeID == target.ID {
				return job, input
			}
			require.NoError(t, configs.System.FinishTask(ctx, job, f.dns.now, nil, "TEST_ONLY_OTHER_NODE"))
		}
		t.Fatal("fixture did not claim the target node's configuration build")
		return nil, biz.ConfigBuildInput{}
	}
	build := func(job *biz.TaskJob, input biz.ConfigBuildInput, wantVersion uint64) configbundle.Bundle {
		t.Helper()
		id, err := configs.Build(ctx, job, input)
		require.NoError(t, err)
		require.Equal(t, target.ID, id)
		require.NoError(t, configs.System.FinishTask(ctx, job, f.dns.now, nil, ""))
		version, err := configs.DesiredVersion(ctx, id)
		require.NoError(t, err)
		require.Equal(t, wantVersion, version)
		file, err := configs.Download(ctx, id, version)
		require.NoError(t, err)
		defer clear(file.Content)
		require.NoError(t, configbundle.Verify(public, file.Metadata, file.Content))
		bundle, err := configbundle.Decode(file.Content)
		require.NoError(t, err)
		return bundle
	}
	check := func(b configbundle.Bundle, want uint32) {
		t.Helper()
		require.Len(t, b.Sites, 1)
		require.Empty(t, b.Streams)
		site, err := configbundle.ParseV2Site(b.Sites[0])
		require.NoError(t, err)
		require.Equal(t, want, site.PackageConnectionLimit)
		require.Equal(t, []string{"ARREARS", "TRAFFIC_EXHAUSTED", "USER"}, site.DisableReasons)
		require.Contains(t, configbundle.RequiredCapabilities(b), configbundle.PackageConnectionLimitCapability)
	}

	before := f.c.ChangeOutbox.Query().CountX(ctx)
	require.ErrorContains(t, configs.RetryPublication(ctx, target.ID), "CAPABILITY_UNSUPPORTED")
	require.Equal(t, before, f.c.ChangeOutbox.Query().CountX(ctx))
	job, input := claim()
	_, err = configs.Build(ctx, job, input)
	require.ErrorContains(t, err, "CAPABILITY_UNSUPPORTED")
	require.Zero(t, f.c.NodeConfigVersion.Query().CountX(ctx))
	require.NoError(t, f.c.NodeAgent.UpdateOne(agent).
		SetCapabilities([]string{configbundle.L2Capability, configbundle.PackageConnectionLimitCapability}).Exec(ctx))
	check(build(job, input, 1), 3) // ceil(5/2) uses the sold snapshot and primary group.

	latestEvent := func(nodeID uint64) *ent.ChangeOutbox {
		t.Helper()
		state, err := configStateRow(ctx, f.c, nodeID, false)
		require.NoError(t, err)
		return f.c.ChangeOutbox.GetX(ctx, state.RequestedGeneration)
	}
	off := false
	otherMember := m403Input(other, "DEFAULT", false)
	otherMember.Enabled = &off
	priorGeneration := latestEvent(target.ID).ID
	f.save(t, m403Input(target, "DEFAULT", false), otherMember)
	event := latestEvent(target.ID)
	require.Greater(t, event.ID, priorGeneration)
	require.Equal(t, "LINE_MEMBERS_UPDATED", event.Reason)
	require.ElementsMatch(t, []uint64{target.ID, other.ID, f.nodes[1].ID}, event.NodeIds)
	f.drain(t)
	job, input = claim()
	check(build(job, input, 2), 5)

	keyEvents := []string{}
	lifecycle := NewNodeLifecycleRepo(configs.Store, configs, configs.System, &m307Keys{events: &keyEvents})
	lifecycle.References = f.refs
	runLifecycle := func(op *ent.NodeLifecycleOperation, wait string) {
		t.Helper()
		due := f.c.Outbox.GetX(ctx, op.TaskID).NextAttemptAt
		if due.After(f.dns.now) {
			f.dns.now = due
		}
		job, err := configs.System.ClaimTask(ctx, f.dns.now, []string{biz.NodeLifecycleTask})
		require.NoError(t, err)
		require.NotNil(t, job)
		require.Equal(t, op.TaskID, job.ID)
		err = lifecycle.Execute(ctx, job)
		if wait != "" {
			var deferred *biz.TaskDeferred
			require.ErrorAs(t, err, &deferred)
			require.Equal(t, wait, deferred.Reason)
		} else {
			require.NoError(t, err)
		}
		require.NoError(t, configs.System.FinishTask(ctx, job, f.dns.now, err, ""))
	}
	disable, err := lifecycle.Start(ctx, biz.NodeLifecycleInput{NodeID: target.ID, Revision: target.Revision, Action: biz.NodeDisable})
	require.NoError(t, err)
	event = latestEvent(f.nodes[1].ID)
	require.Equal(t, "PACKAGE_CONNECTION_LIMIT_CHANGED", event.Reason)
	require.ElementsMatch(t, []uint64{other.ID, f.nodes[1].ID}, event.NodeIds)
	runLifecycle(disable, "DNS_READBACK_PENDING")
	f.drain(t)
	runLifecycle(disable, "")
	require.Equal(t, []string{"revoke"}, keyEvents)

	site := source.policy()
	site.PackageConnectionLimit = 9
	before = f.c.ChangeOutbox.Query().CountX(ctx)
	placed, err = project(f.nodes[1].ID, &site) // Backup group remains available, primary is empty.
	require.NoError(t, err)
	require.False(t, placed)
	require.EqualValues(t, 9, site.PackageConnectionLimit)
	require.Equal(t, []string{"USER"}, site.DisableReasons)
	require.Equal(t, before, f.c.ChangeOutbox.Query().CountX(ctx))
	row := f.c.Node.GetX(ctx, target.ID)
	enable, err := lifecycle.Start(ctx, biz.NodeLifecycleInput{NodeID: target.ID, Revision: row.Revision, Action: biz.NodeEnable})
	require.NoError(t, err)
	placed, err = project(target.ID, &site)
	require.NoError(t, err)
	require.False(t, placed, "PREPARE alone does not authorize staging")
	runLifecycle(enable, "CONFIG_NOT_APPLIED")
	require.Equal(t, []string{"revoke"}, keyEvents)
	require.Equal(t, "SYNC_CONFIG", f.c.NodeLifecycleOperation.GetX(ctx, enable.ID).Stage)
	for _, operationID := range []uint64{0, enable.ID} {
		members, err := f.lines.Members(ctx, f.c, f.group.Id, operationID)
		require.NoError(t, err)
		_, available, err := biz.PackageNodeConnectionShare(5, members)
		require.NoError(t, err)
		require.False(t, available, "a config-stage membership cannot authorize DNS")
	}
	placed, err = project(f.nodes[1].ID, &site)
	require.NoError(t, err)
	require.False(t, placed, "only the restoration target may stage the unavailable primary")
	job, input = claim()
	check(build(job, input, 3), 5)
	require.NoError(t, configs.Result(ctx, target.ID, &agentpb.ConfigResultRequest{Version: 3, Status: "APPLIED"}))
	runLifecycle(enable, "DNS_READBACK_PENDING")
	require.Equal(t, []string{"revoke", "ensure"}, keyEvents)
	placed, err = project(target.ID, &site)
	require.NoError(t, err)
	require.True(t, placed, "newer builds retain the pre-synced site during DNS readback")
	require.EqualValues(t, 5, site.PackageConnectionLimit)
	f.drain(t)
	priorGeneration = latestEvent(target.ID).ID
	runLifecycle(enable, "")
	require.Equal(t, nodelifecycleoperation.StatusDONE, f.c.NodeLifecycleOperation.GetX(ctx, enable.ID).Status)
	event = latestEvent(target.ID)
	require.Greater(t, event.ID, priorGeneration)
	require.Equal(t, "PACKAGE_CONNECTION_LIMIT_CHANGED", event.Reason)
	require.ElementsMatch(t, []uint64{target.ID, other.ID, f.nodes[1].ID}, event.NodeIds)
	job, input = claim()
	check(build(job, input, 4), 5)
}

// R-PKG-11/U-063: a planned monitor withdrawal leaves package configuration
// alone until DNS readback commits the applied availability.
func TestM507PostgresAppliedMonitorAndIPPackageLimits(t *testing.T) {
	c := m501Postgres(t)
	f := newM405(t, c, "postgres")
	ctx := f.ctx()
	first, second := f.line.nodes[0], f.line.nodes[2]
	f.line.save(t, m403Input(first, "DEFAULT", false), m403Input(second, "DEFAULT", false))
	catalog := m501Repo(f.line)
	repo := NewUserPackageRepo(f.line.dns.repo, f.line.lines)
	repo.zone = time.UTC
	f.line.dns.repo.PackageDNS = repo
	group := m501Group(t, catalog, f.line, "FAKE M507 monitored packages")
	request := m501Plan(f.line, group.Id)
	request.Data.SaleScope = trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC)
	request.Data.ConnectionLimit = trans.Ptr(uint32(5))
	plan, err := catalog.CreatePlan(ctx, request)
	require.NoError(t, err)
	customers := c.UserGroup.Create().SetName("FAKE M507 monitored customers").SaveX(ctx)
	require.NoError(t, c.CustomerProfile.Create().SetUserID(2101).SetUserGroupID(customers.ID).Exec(ctx))
	sold := &m502Fixture{m403Fixture: f.line, c: c, repo: repo, plan: plan}
	pkg := sold.open(t, 2101, time.Hour)
	sold.publish(t, pkg)
	source := m507PackageHTTPSiteSource{repo: repo, pkg: pkg, now: f.now}
	assertShare := func(want uint32) {
		t.Helper()
		site := source.policy()
		require.NoError(t, repo.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			placed, err := repo.ProjectPackageHTTPSite(ctx, tx.Client(), second.ID, &site, f.now())
			require.NoError(t, err)
			require.True(t, placed)
			return nil
		}))
		require.Equal(t, want, site.PackageConnectionLimit)
	}
	events := func() []*ent.ChangeOutbox {
		t.Helper()
		return c.ChangeOutbox.Query().Where(changeoutbox.ReasonEQ("PACKAGE_CONNECTION_LIMIT_CHANGED")).Order(changeoutbox.ByID()).AllX(ctx)
	}
	assertShare(3)
	settings, err := f.repo.GetSettings(ctx)
	require.NoError(t, err)
	_, err = f.repo.UpdateSettings(ctx, &pb.UpdateMonitorSettingsRequest{Revision: settings.Revision,
		Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(true)}, UpdateMask: m301Mask("dns_auto_switch_enabled")})
	require.NoError(t, err)
	f.next(t)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	require.True(t, f.target(t).AvailabilityPaused)
	_, err = f.run(t, biz.MonitorConvergeTask)
	var deferred *biz.TaskDeferred
	require.ErrorAs(t, err, &deferred)
	require.Equal(t, "MONITOR_DNS_READBACK_WAIT", deferred.Reason)
	require.False(t, f.target(t).AppliedPaused)
	require.Empty(t, events())
	assertShare(3)
	f.line.drain(t)
	require.True(t, f.target(t).AppliedPaused)
	applied := events()
	require.Len(t, applied, 1)
	require.ElementsMatch(t, []uint64{first.ID, second.ID}, applied[0].NodeIds)
	assertShare(5)
	f.line.dns.now = f.now().Add(5 * time.Second)
	_, err = f.run(t, biz.MonitorConvergeTask)
	require.NoError(t, err)
	require.Len(t, events(), 1, "the already applied receipt must not enqueue a second build")

	// A live additional IP can bring the same node back into the selected pool.
	additional := m403Input(first, "DEFAULT", false)
	additional.NodeIpId = f.line.ip.ID
	f.line.save(t, m403Input(first, "DEFAULT", false), m403Input(second, "DEFAULT", false), additional)
	f.line.drain(t)
	assertShare(3)
	_, err = f.line.dns.repo.Nodes.UpdateIP(ctx, &pb.UpdateNodeIPRequest{
		NodeId: first.ID, Id: f.line.ip.ID, Revision: f.line.ip.Revision,
		Data: &pb.NodeIP{Enabled: trans.Ptr(false)}, UpdateMask: m301Mask("enabled"),
	})
	require.NoError(t, err)
	applied = events()
	require.Len(t, applied, 2)
	require.ElementsMatch(t, []uint64{first.ID, second.ID}, applied[1].NodeIds)
	assertShare(5)
}
