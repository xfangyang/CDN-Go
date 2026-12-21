//go:build integration

package data

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func wafSiteFixture(t *testing.T) (*m506Fixture, *SiteRepo, *WafRepo, *NodeConfigRepo) {
	t.Helper()
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
	return f, sites, NewWafRepo(f.dns.repo.Nodes), configs
}

func (f *m506Fixture) setPackageWAF(t *testing.T, id uint64, allowed bool) {
	t.Helper()
	row, err := f.c.UserPackage.Get(f.ctx, id)
	require.NoError(t, err)
	snapshot := &pb.UserPackageSnapshot{}
	require.NoError(t, protojson.Unmarshal(row.PlanSnapshotJSON, snapshot))
	snapshot.Waf = allowed
	raw, err := protojson.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(id).SetPlanSnapshotJSON(raw).Exec(f.ctx))
}

// R-WAF-02 / §9.14: turning the switch on needs the package's WAF permission; a package that loses
// it turns its sites' switches off, keeps the rest of the tab, and getting it back does not turn
// them on again.
func TestRWAF02PostgresPackagePermissionAndAutoOff(t *testing.T) {
	f, sites, wafs, _ := wafSiteFixture(t)
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	library, err := wafs.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "mine", Rules: []*pb.WafRule{wafTestRule("", "/x")}})
	require.NoError(t, err)
	tab := &pb.SiteWaf{Enabled: true, Modules: map[string]string{"sqli": "observe"}, LibraryIds: []uint64{library.Id}, AutoBanEnabled: true}

	in := s2Site(pkg, "waf.example.test")
	in.Waf = tab
	_, err = sites.Create(f.ctx, m506Customer, in)
	require.Equal(t, "SITE_WAF_NOT_ALLOWED", s2Reason(t, err), "the package has no WAF permission")
	in.Waf = &pb.SiteWaf{Enabled: false, LibraryIds: []uint64{library.Id}}
	site, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err, "a switch that is off needs no permission")
	enable := func(rev uint64) (*pb.Site, error) {
		return sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: rev, Data: &pb.Site{Waf: tab},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"waf"}}})
	}
	_, err = enable(site.Revision)
	require.Equal(t, "SITE_WAF_NOT_ALLOWED", s2Reason(t, err))

	f.setPackageWAF(t, pkg.ID, true)
	on, err := enable(site.Revision)
	require.NoError(t, err)
	require.True(t, on.Waf.GetEnabled())
	require.Equal(t, []uint64{library.Id}, on.Waf.GetLibraryIds())
	usage, err := sites.Usage(f.ctx, f.c, pkg.UserID, pkg.ID)
	require.NoError(t, err)
	require.True(t, usage.WAF, "R-PKG-17 sees the WAF in use")

	// The administrator takes the permission away (the plan has no WAF).
	row, err := f.c.UserPackage.Get(f.ctx, pkg.ID)
	require.NoError(t, err)
	synced, err := f.repo.Sync(f.ctx, &pb.SyncUserPackageRequest{Id: pkg.ID, Revision: row.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"waf"}}})
	require.NoError(t, err)
	require.False(t, synced.Package.Snapshot.GetWaf())
	off, err := sites.Get(f.ctx, m506Customer, site.Id)
	require.NoError(t, err)
	require.False(t, off.Waf.GetEnabled(), "the master switch goes off")
	require.Equal(t, "observe", off.Waf.GetModules()["sqli"], "the rest of the tab stays")
	require.Equal(t, []uint64{library.Id}, off.Waf.GetLibraryIds())
	require.Greater(t, off.Revision, on.Revision)

	// Permission back: the switch stays off until the owner turns it on.
	f.setPackageWAF(t, pkg.ID, true)
	again, err := sites.Get(f.ctx, m506Customer, site.Id)
	require.NoError(t, err)
	require.False(t, again.Waf.GetEnabled())
	back, err := enable(again.Revision)
	require.NoError(t, err)
	require.True(t, back.Waf.GetEnabled())
}

// R-WAF-01: a library in use cannot be deleted, a removed site releases it, and a site may select
// only global libraries and its owner's own.
func TestRWAF01PostgresSiteLibrarySelection(t *testing.T) {
	f, sites, wafs, _ := wafSiteFixture(t)
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	mine, err := wafs.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "mine", Rules: []*pb.WafRule{wafTestRule("", "/x")}})
	require.NoError(t, err)
	other, err := wafs.Create(f.ctx, m506Other, &pb.WafLibrary{Name: "theirs", Rules: []*pb.WafRule{wafTestRule("", "/y")}})
	require.NoError(t, err)

	in := s2Site(pkg, "lib.example.test")
	in.Waf = &pb.SiteWaf{LibraryIds: []uint64{other.Id}}
	_, err = sites.Create(f.ctx, m506Customer, in)
	require.Equal(t, "SITE_WAF_LIBRARY_UNAVAILABLE", s2Reason(t, err), "someone else's library")
	in.Waf = &pb.SiteWaf{LibraryIds: []uint64{999999}}
	_, err = sites.Create(f.ctx, m506Customer, in)
	require.Equal(t, "SITE_WAF_LIBRARY_UNAVAILABLE", s2Reason(t, err), "no such library")

	in.Waf = &pb.SiteWaf{LibraryIds: []uint64{mine.Id}}
	site, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err)
	got, err := wafs.Get(f.ctx, m506Customer, mine.Id)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.UsedBySites)
	require.Equal(t, "WAF_IN_USE", s2Reason(t, wafs.Delete(f.ctx, m506Customer, mine.Id)))

	require.NoError(t, sites.Delete(f.ctx, m506Customer, site.Id, site.Revision))
	require.NoError(t, wafs.Delete(f.ctx, m506Customer, mine.Id), "a removed site must not block deleting the library")
}

// §10.5 / R-WAF-01 / R-WAF-02: an enabled site reaches the node with its libraries (enabled rules
// only), the capabilities follow, an edit of the library republishes, and the switch off or a package
// without the permission removes the WAF from the bundle.
func TestM710PostgresSiteWAFReachesNodes(t *testing.T) {
	f, sites, wafs, configs := wafSiteFixture(t)
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	f.setPackageWAF(t, pkg.ID, true)
	bundle := func() (configbundle.Bundle, []string) {
		t.Helper()
		row, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
		require.NoError(t, err)
		b, required, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
		require.NoError(t, err)
		b.Keys = configbundle.Keys{Day: "2026-12-13", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 32))} // Test-only key.
		require.NoError(t, b.Validate())
		return b, required
	}
	off := wafTestRule("", "/off")
	off.Enable = false
	library, err := wafs.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "mine", Rules: []*pb.WafRule{wafTestRule("", "/x"), off}})
	require.NoError(t, err)
	allow := &pb.WafRule{Id: "a1", Name: "office", Enable: true, Action: "pass",
		MatcherGroups: []*pb.WafGroup{{Matcher: []*pb.WafCondition{{Field: "ip", Op: "in_cidr", Value: []string{"203.0.113.0/24"}}}}}}
	in := s2Site(pkg, "node.example.test")
	in.Waf = &pb.SiteWaf{Enabled: true, Modules: map[string]string{"sqli": "disabled", "xss": "disabled"}, LibraryIds: []uint64{library.Id},
		Allow: []*pb.WafRule{allow}, AutoBanEnabled: true, AutoBanThreshold: 30}
	site, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err)

	b, required := bundle()
	policy, err := configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.NotNil(t, policy.WAF)
	require.Equal(t, []string{itoa(library.Id)}, policy.WAF.Libraries)
	require.Equal(t, 30, policy.WAF.AutoBan.Threshold)
	require.Equal(t, 60, policy.WAF.AutoBan.WindowSeconds)
	require.Len(t, policy.WAF.Allow, 1)
	require.Len(t, b.WAFLibraries, 1)
	lib, err := configbundle.ParseWAFLibrary(b.WAFLibraries[0])
	require.NoError(t, err)
	require.Len(t, lib.Rules, 1, "a disabled rule is not sent")
	require.Contains(t, required, configbundle.WAFCapability)
	require.NotContains(t, required, configbundle.WAFLibinjectionCapability, "sqli and xss are off")

	// The default modules include SQL injection and XSS: libinjection is needed.
	site, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: site.Revision,
		Data:       &pb.Site{Waf: &pb.SiteWaf{Enabled: true, LibraryIds: []uint64{library.Id}}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"waf"}}})
	require.NoError(t, err)
	_, required = bundle()
	require.Contains(t, required, configbundle.WAFLibinjectionCapability)

	// Editing the library republishes the site. / R-SITE-08
	before := f.c.ChangeOutbox.Query().CountX(f.ctx)
	library.Rules = library.Rules[:1]
	library.Rules[0].Name = "renamed"
	_, err = wafs.Update(f.ctx, m506Customer, &pb.UpdateWafLibraryRequest{Id: library.Id, Data: library})
	require.NoError(t, err)
	require.Greater(t, f.c.ChangeOutbox.Query().CountX(f.ctx), before)

	// R-WAF-02: without the package permission nothing is projected, even with the switch stored on.
	f.setPackageWAF(t, pkg.ID, false)
	b, required = bundle()
	policy, err = configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Nil(t, policy.WAF)
	require.Empty(t, b.WAFLibraries)
	require.NotContains(t, required, configbundle.WAFCapability)
	require.NotZero(t, site.Id)
}

func itoa(id uint64) string { return strconv.FormatUint(id, 10) }

// §9.14 全局 WAF 配置 / R-CFG-01: the firewall.waf section reaches a node only once configured,
// resolved global → node.
func TestM710PostgresGlobalWAFSettingReachesNodes(t *testing.T) {
	f, _, _, configs := wafSiteFixture(t)
	nodes := f.dns.repo.Nodes
	snapshot := func() (configbundle.Bundle, []string) {
		t.Helper()
		row, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
		require.NoError(t, err)
		b, required, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
		require.NoError(t, err)
		return b, required
	}
	update := func(scope string, id uint64, values string) error {
		t.Helper()
		current, err := nodes.GetScoped(f.ctx, &pb.GetScopedSettingRequest{Category: "FIREWALL_WAF", Scope: scope, ScopeId: id})
		require.NoError(t, err)
		_, err = nodes.UpdateScoped(f.ctx, &pb.UpdateScopedSettingRequest{Category: "FIREWALL_WAF", Scope: scope, ScopeId: id,
			Revision: current.Revision, ValuesJson: values, UpdateMask: m301Mask("values_json")}, 1)
		return err
	}
	b, required := snapshot()
	require.NotContains(t, b.Firewall, "waf", "nothing configured: older nodes keep working")
	require.NotContains(t, required, configbundle.WAFCapability)

	require.Error(t, update("GLOBAL", 0, `{"limits":{"json_depth":0}}`))
	require.Error(t, update("GLOBAL", 0, `{"limits":{"nope":1}}`))
	require.NoError(t, update("GLOBAL", 0, `{"limits":{"json_depth":32,"scan_bytes":1048576}}`))
	b, required = snapshot()
	var waf firewallsetting.WAF
	require.NoError(t, json.Unmarshal(b.Firewall["waf"], &waf))
	require.True(t, waf.Enabled)
	require.Equal(t, 32, waf.Limits.JSONDepth)
	require.Equal(t, 1048576, waf.Limits.ScanBytes)
	require.Equal(t, 1024, waf.Limits.ParamChecks, "a limit nobody set keeps its default")
	require.Contains(t, required, configbundle.WAFCapability)
	require.NoError(t, configbundle.ValidateFirewall(b.Firewall))

	// A node-level value wins over the global one.
	require.NoError(t, update("NODE", f.nodes[0].ID, `{"enabled":false,"limits":{"json_depth":8}}`))
	b, _ = snapshot()
	require.NoError(t, json.Unmarshal(b.Firewall["waf"], &waf))
	require.False(t, waf.Enabled)
	require.Equal(t, 8, waf.Limits.JSONDepth)
	require.Equal(t, 1048576, waf.Limits.ScanBytes)
}
