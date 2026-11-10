package data

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/dnsprovider"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
)

type m403References struct {
	roots []uint64
	used  bool
}

func (s *m403References) Roots(context.Context, *ent.Client, uint64) ([]uint64, error) {
	return slices.Clone(s.roots), nil
}
func (s *m403References) DeletionUsed(context.Context, *ent.Client, uint64) (bool, error) {
	return s.used, nil
}
func (r *m403References) PublishingRoots(ctx context.Context, c *ent.Client, lineID uint64) ([]uint64, error) {
	return r.Roots(ctx, c, lineID)
}
func (*m403References) KnownTables() []string { return nil }

type m403Provider struct{ *m402AccountProvider }

func (p *m403Provider) Capabilities() dnsprovider.Capabilities {
	return dnsprovider.Capabilities{Provider: p.config.Provider, Weights: p.config.Provider != "cloudflare", Lines: p.config.Provider != "cloudflare", RecordSets: p.config.Provider == "huaweicloud"}
}
func (p *m403Provider) Lines(ctx context.Context, z dnsprovider.Zone) ([]dnsprovider.Line, error) {
	if _, e := p.m402AccountProvider.Lines(ctx, z); e != nil {
		return nil, e
	}
	rows := []dnsprovider.Line{{Code: "DEFAULT", ProviderID: "default"}}
	if p.config.Provider != "cloudflare" {
		rows = append(rows, dnsprovider.Line{Code: "CN_TELECOM", ProviderID: "telecom"}, dnsprovider.Line{Code: "CN_UNICOM", ProviderID: "unicom"})
	}
	return rows, nil
}

type m403Fixture struct {
	dns    *m402Fixture
	lines  *LineGroupRepo
	refs   *DNSNodeReferences
	source *m403References
	group  *pb.LineGroup
	nodes  []*ent.Node
	ip     *ent.NodeIP
}

func newM403(t *testing.T, c *ent.Client, driver string) *m403Fixture {
	return newM403WithNodes(t, c, driver, nil)
}
func newM403WithNodes(t *testing.T, c *ent.Client, driver string, existing []*ent.Node) *m403Fixture {
	t.Helper()
	dns := newM402(t, c, driver)
	dns.repo.BuildProvider = func(config dnsprovider.Config) (dnsprovider.Provider, error) {
		return &m403Provider{&m402AccountProvider{store: dns.provider, config: config}}, nil
	}
	lines := NewLineGroupRepo(dns.repo)
	source := &m403References{}
	lines.References = source
	refs := &DNSNodeReferences{DNS: dns.repo, Lines: lines}
	dns.repo.References = append(dns.repo.References, lines)
	dns.repo.LineGuard = lines.GuardTask
	dns.repo.Nodes.References = []NodeReferenceChecks{refs}
	f := &m403Fixture{dns: dns, lines: lines, refs: refs, source: source}
	var e error
	if len(existing) > 0 {
		f.nodes = existing
	} else {
		area, e := c.Area.Create().SetName("FAKE_M403 area").Save(dns.ctx)
		require.NoError(t, e)
		for _, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
			n, e := c.Node.Create().SetName("FAKE_M403 node").SetAreaID(area.ID).SetMainIP(ip).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(dns.ctx)
			require.NoError(t, e)
			f.nodes = append(f.nodes, n)
		}
	}
	f.ip, e = c.NodeIP.Create().SetNodeID(f.nodes[0].ID).SetIP("192.0.2.11").Save(dns.ctx)
	require.NoError(t, e)
	f.group, e = lines.Create(dns.ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{Name: trans.Ptr("FAKE_M403 group"), AreaId: trans.Ptr(f.nodes[0].AreaID)}})
	require.NoError(t, e)
	return f
}
func (f *m403Fixture) save(t *testing.T, members ...*pb.LineMemberInput) *pb.LineConfiguration {
	t.Helper()
	g, e := f.lines.Get(f.dns.ctx, f.group.Id)
	require.NoError(t, e)
	got, e := f.lines.SaveMembers(f.dns.ctx, &pb.SaveLineMembersRequest{Id: g.Id, Revision: g.Revision, Members: members})
	require.NoError(t, e)
	f.group = got.Group
	return got
}
func m403Input(n *ent.Node, line string, backup bool) *pb.LineMemberInput {
	d := &pb.LineMemberInput{NodeId: n.ID, DnsLine: line}
	if backup {
		d.Role = trans.Ptr(pb.LineMemberRole_LINE_MEMBER_ROLE_BACKUP)
	}
	return d
}
func (f *m403Fixture) drain(t *testing.T) {
	t.Helper()
	for range 64 {
		job, e := f.dns.repo.System.ClaimTask(f.dns.ctx, f.dns.now, []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		if job == nil {
			return
		}
		e = f.dns.repo.Execute(f.dns.ctx, job)
		var cancel *biz.TaskCancellation
		reason := ""
		if errors.As(e, &cancel) {
			reason = cancel.Reason
		} else {
			require.NoError(t, e)
		}
		require.NoError(t, f.dns.repo.System.FinishTask(f.dns.ctx, job, f.dns.now, e, reason))
	}
	t.Fatal("DNS fixture did not drain")
}

func TestM403UnboundCRUDAndFrozenU058U061(t *testing.T) {
	runM403CRUD(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403CRUD(t *testing.T, c *ent.Client, driver string) {
	f := newM403(t, c, driver)
	ctx := f.dns.ctx
	require.Regexp(t, `^[a-z0-9]{12}$`, f.group.GetResolveLabel())
	_, e := f.lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{Name: trans.Ptr("duplicate"), AreaId: f.group.AreaId, ResolveLabel: f.group.ResolveLabel}})
	require.Error(t, e)
	_, e = f.lines.Update(ctx, &pb.UpdateLineGroupRequest{Id: f.group.Id, Revision: f.group.Revision, Data: &pb.LineGroup{ResolveLabel: trans.Ptr("changed")}, UpdateMask: m301Mask("resolve_label")})
	require.Error(t, e)
	main, extra := m403Input(f.nodes[0], "DEFAULT", false), m403Input(f.nodes[0], "DEFAULT", true)
	extra.NodeIpId = f.ip.ID
	other := m403Input(f.nodes[1], "CN_TELECOM", false)
	other.Weight = trans.Ptr(uint32(80))
	got := f.save(t, main, extra, other)
	require.Equal(t, pb.LineValidationStatus_LINE_VALIDATION_STATUS_PENDING_ROOT, got.Group.ValidationStatus)
	require.Empty(t, got.Targets)
	require.Zero(t, c.DNSRecordState.Query().CountX(ctx))
	require.Zero(t, f.dns.provider.creates)
	require.Error(t, NewAreaRepo(f.dns.repo.Nodes).Delete(ctx, f.nodes[0].AreaID))
	require.Error(t, f.dns.repo.Nodes.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: f.nodes[0].ID, Id: f.ip.ID, Revision: f.ip.Revision}))
	_, e = f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: 1, Members: []*pb.LineMemberInput{main}})
	require.Error(t, e)
	require.NoError(t, c.Node.UpdateOneID(f.nodes[0].ID).SetStatus(node.StatusDISABLED).Exec(ctx))
	before := c.LineMember.Query().Where(linemember.NodeIDEQ(f.nodes[0].ID)).AllX(ctx)
	other.Weight = trans.Ptr(uint32(50))
	f.save(t, main, extra, other)
	for _, m := range before {
		require.Equal(t, m.Revision, c.LineMember.GetX(ctx, m.ID).Revision, "unchanged frozen rows must not be rewritten")
	}
	for _, members := range [][]*pb.LineMemberInput{{other}, {main, other}, {main, extra, other, m403Input(f.nodes[0], "CN_UNICOM", false)}} {
		_, e = f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: f.group.Revision, Members: members})
		require.Error(t, e)
	}
	require.Error(t, f.lines.Delete(ctx, f.group.Id, f.group.Revision))
	_, e = f.lines.Update(ctx, &pb.UpdateLineGroupRequest{Id: f.group.Id, Revision: f.group.Revision, Data: &pb.LineGroup{Remark: trans.Ptr("FAKE_M403 metadata remains editable")}, UpdateMask: m301Mask("remark")})
	require.NoError(t, e)
	require.NoError(t, c.Node.UpdateOneID(f.nodes[0].ID).SetStatus(node.StatusENABLED).Exec(ctx))
	f.save(t, other)
	require.NoError(t, f.dns.repo.Nodes.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: f.nodes[0].ID, Id: f.ip.ID, Revision: f.ip.Revision}))
	f.source.used = true
	require.Error(t, f.lines.Delete(ctx, f.group.Id, f.group.Revision))
	f.source.used = false
	require.NoError(t, f.lines.Delete(ctx, f.group.Id, f.group.Revision))
	require.Zero(t, c.LineMember.Query().CountX(ctx))
}

func TestM403NativePublicationAndRecoveryRLINE0205(t *testing.T) {
	runM403Publication(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403Publication(t *testing.T, c *ent.Client, driver string) {
	f := newM403(t, c, driver)
	ctx := f.dns.ctx
	f.source.roots = []uint64{f.dns.root.Id}
	main, backup := m403Input(f.nodes[0], "DEFAULT", false), m403Input(f.nodes[1], "DEFAULT", true)
	f.save(t, main, backup)
	f.drain(t)
	require.Len(t, f.dns.provider.rows, 1)
	for _, r := range f.dns.provider.rows {
		require.Equal(t, []string{f.nodes[0].MainIP}, r.Values)
		require.Nil(t, r.Weight)
	}
	main.Enabled = trans.Ptr(false)
	f.save(t, main, backup)
	f.drain(t)
	require.Len(t, f.dns.provider.rows, 1)
	for _, r := range f.dns.provider.rows {
		require.Equal(t, []string{f.nodes[1].MainIP}, r.Values)
	}
	main.Enabled = trans.Ptr(true)
	f.save(t, main, backup)
	f.drain(t)
	require.Len(t, f.dns.provider.rows, 1)
	for _, r := range f.dns.provider.rows {
		require.Equal(t, []string{f.nodes[0].MainIP}, r.Values)
	}
	states := c.DNSRecordState.Query().AllX(ctx)
	for _, s := range states {
		require.Equal(t, s.DesiredGeneration, s.ReadbackGeneration)
	}
	count := c.DNSRecordTask.Query().CountX(ctx)
	f.save(t, main, backup)
	require.Equal(t, count, c.DNSRecordTask.Query().CountX(ctx), "same expectation is idempotent")
	_, e := f.dns.repo.UpdateRoot(ctx, &pb.UpdateRootDomainRequest{Id: f.dns.root.Id, Revision: f.dns.root.Revision, Data: &pb.RootDomain{Domain: trans.Ptr("different.example.test")}, UpdateMask: m301Mask("domain")})
	require.Error(t, e)
}

func TestM403UnexecutedCreateWithdrawal(t *testing.T) {
	runM403Unexecuted(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403Unexecuted(t *testing.T, c *ent.Client, driver string) {
	f := newM403(t, c, driver)
	f.source.roots = []uint64{f.dns.root.Id}
	f.save(t, m403Input(f.nodes[0], "DEFAULT", false))
	f.save(t)
	f.drain(t)
	require.Zero(t, f.dns.provider.creates)
	require.Zero(t, f.dns.provider.deletes)
	s := c.DNSRecordState.Query().OnlyX(f.dns.ctx)
	require.Equal(t, "DELETE", string(s.Operation))
	require.Equal(t, s.DesiredGeneration, s.ReadbackGeneration)
}

func TestM403BindingCapabilitiesAndFallbackU059U060(t *testing.T) {
	runM403Binding(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403Binding(t *testing.T, c *ent.Client, driver string) {
	f := newM403(t, c, driver)
	ctx := f.dns.ctx
	a := m403Input(f.nodes[0], "CN_TELECOM", false)
	a.Weight = trans.Ptr(uint32(10))
	a.BackupDefault = trans.Ptr(true)
	b := proto.Clone(a).(*pb.LineMemberInput)
	b.DnsLine = "CN_UNICOM"
	b.Weight = trans.Ptr(uint32(80))
	_, e := f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: f.group.Revision, Members: []*pb.LineMemberInput{a, b}})
	require.Error(t, e)
	require.Zero(t, c.LineMember.Query().CountX(ctx))
	b.Weight = trans.Ptr(uint32(10))
	f.save(t, a, b)
	require.Error(t, f.dns.repo.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return f.lines.ValidateBindingTx(ctx, tx.Client(), f.group.Id, []uint64{f.dns.root.Id})
	}))
	require.Zero(t, c.DNSRecordState.Query().CountX(ctx))
	credentials, _ := json.Marshal(biz.DNSCredentials{Credentials: map[string]string{"access_key": "FAKE_M403_KEY", "secret_key": "FAKE_M403_SECRET"}})
	account, e := f.dns.repo.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE_M403 weighted"), Provider: trans.Ptr("huaweicloud"), CredentialsJson: trans.Ptr(string(credentials)), Ttl: trans.Ptr(uint32(600))}})
	require.NoError(t, e)
	root, e := f.dns.repo.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("second.example.test"), DnsAccountId: trans.Ptr(account.Id)}})
	require.NoError(t, e)
	require.NoError(t, f.lines.ValidateBindingTx(ctx, c, f.group.Id, []uint64{root.Id}))
	f.source.roots = []uint64{root.Id}
	f.save(t, a, b)
	f.drain(t)
	require.Len(t, f.dns.provider.rows, 3, "two original lines and one deduplicated DEFAULT fallback")
	for _, r := range f.dns.provider.rows {
		require.Equal(t, int64(10), *r.Weight)
	}
	f.source.roots = []uint64{root.Id, f.dns.root.Id}
	_, e = f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: f.group.Revision, Members: []*pb.LineMemberInput{a, b}})
	require.Error(t, e)
	require.Len(t, f.dns.provider.rows, 3)
	require.Equal(t, f.group.Revision, c.LineGroup.GetX(ctx, f.group.Id).Revision)
	// A disabled/temporarily unavailable non-1 weight cannot bypass U-060.
	plain := m403Input(f.nodes[1], "DEFAULT", false)
	plain.Weight = trans.Ptr(uint32(2))
	plain.Enabled = trans.Ptr(false)
	f.source.roots = nil
	f.save(t, plain)
	require.Error(t, f.lines.ValidateBindingTx(ctx, c, f.group.Id, []uint64{f.dns.root.Id}))
	plain.Weight = trans.Ptr(uint32(1))
	f.save(t, plain)
	require.NoError(t, f.lines.ValidateBindingTx(ctx, c, f.group.Id, []uint64{root.Id, f.dns.root.Id}))
	require.Zero(t, c.DNSRecordState.Query().Where(dnsrecordstate.RootDomainIDEQ(f.dns.root.Id)).CountX(ctx), "validation alone does not publish")
	f.drain(t)
}

func TestM403AdditionalIPEligibilityProjectsDNS(t *testing.T) {
	runM403IP(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403IP(t *testing.T, c *ent.Client, driver string) {
	f := newM403(t, c, driver)
	ctx := f.dns.ctx
	f.source.roots = []uint64{f.dns.root.Id}
	extra, backup := m403Input(f.nodes[0], "DEFAULT", false), m403Input(f.nodes[1], "DEFAULT", true)
	extra.NodeIpId = f.ip.ID
	f.save(t, extra, backup)
	f.drain(t)
	for _, r := range f.dns.provider.rows {
		require.Equal(t, []string{f.ip.IP}, r.Values)
	}
	for _, enabled := range []bool{false, true} {
		ip := c.NodeIP.GetX(ctx, f.ip.ID)
		_, e := f.dns.repo.Nodes.UpdateIP(ctx, &pb.UpdateNodeIPRequest{NodeId: ip.NodeID, Id: ip.ID, Revision: ip.Revision, Data: &pb.NodeIP{Enabled: trans.Ptr(enabled)}, UpdateMask: m301Mask("enabled")})
		require.NoError(t, e)
		f.drain(t)
		require.Len(t, f.dns.provider.rows, 1)
		want := f.nodes[1].MainIP
		if enabled {
			want = f.ip.IP
		}
		for _, r := range f.dns.provider.rows {
			require.Equal(t, []string{want}, r.Values)
		}
	}
	f.save(t, backup)
	ip := c.NodeIP.GetX(ctx, f.ip.ID)
	request := &pb.DeleteNodeIPRequest{NodeId: ip.NodeID, Id: ip.ID, Revision: ip.Revision}
	require.Error(t, f.dns.repo.Nodes.DeleteIP(ctx, request), "pending DNS withdrawal still owns the additional IP")
	f.drain(t)
	require.NoError(t, f.dns.repo.Nodes.DeleteIP(ctx, request))
}
