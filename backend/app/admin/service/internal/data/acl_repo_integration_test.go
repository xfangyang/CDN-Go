//go:build integration

package data

import (
	"encoding/json"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func aclTestRepos(t *testing.T) (*m506Fixture, *AclRepo, *SiteRepo) {
	t.Helper()
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	return f, NewAclRepo(sites), sites
}

func aclTestInput(name string, rules ...*pb.AclRule) *pb.Acl {
	if len(rules) == 0 {
		rules = []*pb.AclRule{{Action: "DENY", Conditions: []*pb.CcCondition{{Field: "ip", Op: "in_cidr", Values: []string{"203.0.113.0/24"}}}}}
	}
	return &pb.Acl{Name: name, DefaultAction: "ALLOW", Enabled: true, Rules: rules}
}

// R-ACL-01: rules keep the order they were saved in, with the default action.
func TestRACL01PostgresRulesKeepOrder(t *testing.T) {
	f, repo, _ := aclTestRepos(t)
	rule := func(action, path string) *pb.AclRule {
		return &pb.AclRule{Action: action, Conditions: []*pb.CcCondition{{Field: "uri_path", Op: "prefix", Values: []string{path}}}}
	}
	created, err := repo.Create(f.ctx, m506Customer, &pb.Acl{Name: "ordered", DefaultAction: "DENY", Enabled: true,
		Rules: []*pb.AclRule{rule("ALLOW", "/c"), rule("DENY", "/a"), rule("ALLOW", "/b")}})
	require.NoError(t, err)
	require.Equal(t, "DENY", created.DefaultAction)
	var paths []string
	for _, r := range created.Rules {
		paths = append(paths, r.Conditions[0].Values[0])
	}
	require.Equal(t, []string{"/c", "/a", "/b"}, paths)

	created.Rules = []*pb.AclRule{rule("DENY", "/z"), rule("ALLOW", "/y")}
	updated, err := repo.Update(f.ctx, m506Customer, &pb.UpdateAclRequest{Id: created.Id, Data: created})
	require.NoError(t, err)
	require.EqualValues(t, created.Revision+1, updated.Revision)
	require.Len(t, updated.Rules, 2)
	require.Equal(t, "/z", updated.Rules[0].Conditions[0].Values[0])

	_, err = repo.Update(f.ctx, m506Customer, &pb.UpdateAclRequest{Id: created.Id, Data: created})
	require.Equal(t, "ACL_CONFLICT_REVISION", s2Reason(t, err), "a stale revision is refused")
}

// R-ACL-02: an ACL with no rules cannot be saved.
func TestRACL02PostgresEmptyRulesRefused(t *testing.T) {
	f, repo, _ := aclTestRepos(t)
	_, err := repo.Create(f.ctx, m506Customer, &pb.Acl{Name: "empty", DefaultAction: "ALLOW", Enabled: true})
	require.Equal(t, "ACL_EMPTY_RULES", s2Reason(t, err))
	created, err := repo.Create(f.ctx, m506Customer, aclTestInput("fine"))
	require.NoError(t, err)
	created.Rules = nil
	_, err = repo.Update(f.ctx, m506Customer, &pb.UpdateAclRequest{Id: created.Id, Data: created})
	require.Equal(t, "ACL_EMPTY_RULES", s2Reason(t, err))
}

// R-ACL-02: an ACL a site uses cannot be deleted; once the site stops using it
// or is deleted it can.
func TestRACL02PostgresInUseCannotBeDeleted(t *testing.T) {
	f, repo, sites := aclTestRepos(t)
	mine := f.open(t, m506Customer, 72*time.Hour)
	acl, err := repo.Create(f.ctx, m506Customer, aclTestInput("block-lab"))
	require.NoError(t, err)

	input := s2Site(mine, "acl.example.test")
	input.AclId = trans.Ptr(acl.Id)
	site, err := sites.Create(f.ctx, m506Customer, input)
	require.NoError(t, err)
	require.Equal(t, acl.Id, site.GetAclId())

	list, err := repo.List(f.ctx, m506Customer, &pb.ListAclsRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, list.Items[0].UsedBySites)
	require.Equal(t, "ACL_IN_USE", s2Reason(t, repo.Delete(f.ctx, m506Customer, acl.Id)))

	// Dropping the reference frees it.
	site, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: site.Revision,
		Data: &pb.Site{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"acl_id"}}})
	require.NoError(t, err)
	require.Zero(t, site.GetAclId())
	require.NoError(t, repo.Delete(f.ctx, m506Customer, acl.Id))
	list, err = repo.List(f.ctx, m506Customer, &pb.ListAclsRequest{})
	require.NoError(t, err)
	require.Empty(t, list.Items)
}

// R-ACL-02: a deleted site no longer holds its ACL.
func TestRACL02PostgresDeletedSiteReleasesACL(t *testing.T) {
	f, repo, sites := aclTestRepos(t)
	mine := f.open(t, m506Customer, 72*time.Hour)
	acl, err := repo.Create(f.ctx, m506Customer, aclTestInput("temp"))
	require.NoError(t, err)
	input := s2Site(mine, "gone.example.test")
	input.AclId = trans.Ptr(acl.Id)
	site, err := sites.Create(f.ctx, m506Customer, input)
	require.NoError(t, err)
	require.NoError(t, sites.Delete(f.ctx, m506Customer, site.Id, site.Revision))
	require.NoError(t, repo.Delete(f.ctx, m506Customer, acl.Id), "a deleted site must not block deleting the ACL")
}

// A site can use only an enabled ACL that is its owner's own or a system one.
func TestM706PostgresSiteACLMustBeUsable(t *testing.T) {
	f, repo, sites := aclTestRepos(t)
	mine := f.open(t, m506Customer, 72*time.Hour)
	system, err := repo.Create(f.ctx, 0, aclTestInput("system-deny"))
	require.NoError(t, err)
	require.True(t, system.System)
	others, err := repo.Create(f.ctx, m506Other, aclTestInput("others"))
	require.NoError(t, err)
	off := aclTestInput("off")
	off.Enabled = false
	disabled, err := repo.Create(f.ctx, m506Customer, off)
	require.NoError(t, err)

	for _, bad := range []uint64{others.Id, disabled.Id, 999999} {
		in := s2Site(mine, "x.example.test")
		in.AclId = trans.Ptr(bad)
		_, err = sites.Create(f.ctx, m506Customer, in)
		require.Equal(t, "ACL_UNUSABLE", s2Reason(t, err), "acl %d", bad)
	}
	in := s2Site(mine, "sys.example.test")
	in.AclId = trans.Ptr(system.Id)
	site, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err)
	require.Equal(t, system.Id, site.GetAclId())
}

// Ownership: customers see their own plus enabled system ACLs, never another
// customer's, and cannot change a system one; the admin portal changes system ones only.
func TestM706PostgresOwnership(t *testing.T) {
	f, repo, _ := aclTestRepos(t)
	system, err := repo.Create(f.ctx, 0, aclTestInput("system"))
	require.NoError(t, err)
	mine, err := repo.Create(f.ctx, m506Customer, aclTestInput("mine"))
	require.NoError(t, err)
	other, err := repo.Create(f.ctx, m506Other, aclTestInput("other"))
	require.NoError(t, err)

	list, err := repo.List(f.ctx, m506Customer, &pb.ListAclsRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 2)
	list, err = repo.List(f.ctx, 0, &pb.ListAclsRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, system.Id, list.Items[0].Id)

	system.Name = "renamed"
	_, err = repo.Update(f.ctx, m506Customer, &pb.UpdateAclRequest{Id: system.Id, Data: system})
	require.Equal(t, "ACL_SYSTEM_READONLY", s2Reason(t, err))
	require.Equal(t, "ACL_SYSTEM_READONLY", s2Reason(t, repo.Delete(f.ctx, m506Customer, system.Id)))
	require.Equal(t, "ACL_NOT_FOUND", s2Reason(t, repo.Delete(f.ctx, m506Customer, other.Id)))
	require.Equal(t, "ACL_NOT_FOUND", s2Reason(t, repo.Delete(f.ctx, 0, mine.Id)))
	_, err = repo.Create(f.ctx, m506Customer, aclTestInput("mine"))
	require.Equal(t, "ACL_NAME_TAKEN", s2Reason(t, err))
}

// Per-owner caps: the rule cap and the ACL count cap.
func TestM706PostgresCaps(t *testing.T) {
	f, repo, _ := aclTestRepos(t)
	rule := &pb.AclRule{Action: "DENY", Conditions: []*pb.CcCondition{{Field: "ip", Op: "eq", Values: []string{"192.0.2.1"}}}}
	many := make([]*pb.AclRule, biz.DefaultACLRules+1)
	for i := range many {
		many[i] = rule
	}
	_, err := repo.Create(f.ctx, m506Customer, &pb.Acl{Name: "big", DefaultAction: "ALLOW", Enabled: true, Rules: many})
	require.Equal(t, "ACL_RULE_LIMIT", s2Reason(t, err))

	for i := 0; i < int(biz.DefaultRelatedMinimum); i++ {
		_, err = repo.Create(f.ctx, m506Customer, aclTestInput("n"+string(rune('a'+i))))
		require.NoError(t, err)
	}
	_, err = repo.Create(f.ctx, m506Customer, aclTestInput("one-too-many"))
	require.Equal(t, "ACL_QUOTA_EXCEEDED", s2Reason(t, err))
}

// R-ACL-01: a site's ACL reaches the node in saved order; editing the ACL republishes the sites using it.
func TestRACL01PostgresACLReachesNodesAndEditsRepublish(t *testing.T) {
	f, repo, sites := aclTestRepos(t)
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	snapshot := func() configbundle.HTTPSitePolicy {
		t.Helper()
		row, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
		require.NoError(t, err)
		b, _, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
		require.NoError(t, err)
		require.Len(t, b.Sites, 1)
		policy, err := configbundle.ParseV2Site(b.Sites[0])
		require.NoError(t, err)
		return policy
	}
	acl, err := repo.Create(f.ctx, m506Customer, aclTestInput("lab",
		&pb.AclRule{Action: "ALLOW", Conditions: []*pb.CcCondition{{Field: "ip", Op: "in_cidr", Values: []string{"10.0.0.0/8"}}}},
		&pb.AclRule{Action: "DENY", Conditions: []*pb.CcCondition{{Field: "uri_path", Op: "prefix", Values: []string{"/admin"}}}}))
	require.NoError(t, err)
	in := s2Site(pkg, "acl.example.test")
	in.AclId = trans.Ptr(acl.Id)
	site, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err)

	got := snapshot()
	require.NotNil(t, got.ACL)
	require.Equal(t, "ALLOW", got.ACL.DefaultAction)
	require.Equal(t, []string{"ALLOW", "DENY"}, []string{got.ACL.Rules[0].Action, got.ACL.Rules[1].Action})

	before := f.c.ChangeOutbox.Query().CountX(f.ctx)
	acl.Rules = acl.Rules[1:]
	updated, err := repo.Update(f.ctx, m506Customer, &pb.UpdateAclRequest{Id: acl.Id, Data: acl})
	require.NoError(t, err)
	require.EqualValues(t, 1, updated.UsedBySites)
	require.Greater(t, f.c.ChangeOutbox.Query().CountX(f.ctx), before, "editing the ACL must republish the site")
	require.Len(t, snapshot().ACL.Rules, 1)

	// Switching the ACL off removes it from the node's policy.
	updated.Enabled = false
	_, err = repo.Update(f.ctx, m506Customer, &pb.UpdateAclRequest{Id: acl.Id, Data: updated})
	require.NoError(t, err)
	require.Nil(t, snapshot().ACL)
	require.NotZero(t, site.Id)
}

// §9.12 全局 CC 配置 / R-CFG-01 / R-CC-07: the firewall section reaches a node only once configured,
// resolved global → node, and ipset bans need the ipset capability.
func TestM704PostgresFirewallSettingReachesNodes(t *testing.T) {
	f, _, _ := aclTestRepos(t)
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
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
		current, err := nodes.GetScoped(f.ctx, &pb.GetScopedSettingRequest{Category: "FIREWALL_CC", Scope: scope, ScopeId: id})
		require.NoError(t, err)
		_, err = nodes.UpdateScoped(f.ctx, &pb.UpdateScopedSettingRequest{Category: "FIREWALL_CC", Scope: scope, ScopeId: id,
			Revision: current.Revision, ValuesJson: values, UpdateMask: m301Mask("values_json")}, 1)
		return err
	}

	b, required := snapshot()
	require.Empty(t, b.Firewall, "nothing configured: older nodes keep working")
	require.NotContains(t, required, firewallsetting.Capability)

	require.Error(t, update("GLOBAL", 0, `{"block_mode":"BAN"}`))
	require.Error(t, update("GLOBAL", 0, `{"global_blacklist":"not an address"}`))
	require.NoError(t, update("GLOBAL", 0, `{"ban_seconds":600,"global_blacklist":"# probe\n203.0.113.0/24\n","block_mode":"DROP"}`))
	b, required = snapshot()
	var cc firewallsetting.CC
	require.NoError(t, json.Unmarshal(b.Firewall["cc"], &cc))
	require.Equal(t, 600, cc.BanSeconds)
	require.Equal(t, "DROP", cc.BlockMode)
	require.Equal(t, []string{"203.0.113.0/24"}, cc.Blacklist)
	require.True(t, cc.Enabled)
	require.Contains(t, required, firewallsetting.Capability)
	require.NotContains(t, required, firewallsetting.IPSetCapability)
	require.NoError(t, configbundle.ValidateFirewall(b.Firewall))

	// A node-level value wins over the global one; ipset needs its own capability.
	require.NoError(t, update("NODE", f.nodes[0].ID, `{"enabled":false,"block_mode":"IPSET"}`))
	b, required = snapshot()
	require.NoError(t, json.Unmarshal(b.Firewall["cc"], &cc))
	require.False(t, cc.Enabled)
	require.Equal(t, "IPSET", cc.BlockMode)
	require.Equal(t, 600, cc.BanSeconds)
	require.Contains(t, required, firewallsetting.IPSetCapability)
}
