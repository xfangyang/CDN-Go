package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/enttest"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

func m403LifecycleFixture(t *testing.T, c *ent.Client, driver string) (*m303Fixture, *m403Fixture, *NodeLifecycleRepo, *[]string) {
	t.Helper()
	config := m303Repository(t, c, driver)
	// DNS wire contexts use real deadlines. Refresh the test grant at the shared
	// current clock instead of borrowing M3's deliberately historical clock.
	config.f.now = time.Now().UTC()
	m206Activate(t, config.f.license, config.f.signer)
	n, e := c.Node.Get(t.Context(), config.id)
	require.NoError(t, e)
	f := newM403WithNodes(t, c, driver, []*ent.Node{n})
	f.source.roots = []uint64{f.dns.root.Id}
	f.dns.repo.Nodes.Now = func() time.Time { return config.f.now }
	f.dns.repo.System.Now = f.dns.repo.Nodes.Now
	config.r.Store.References = []NodeReferenceChecks{f.refs}
	events := []string{}
	life := NewNodeLifecycleRepo(config.r.Store, config.r, config.r.System, &m307Keys{events: &events})
	life.References = f.refs
	return config, f, life, &events
}
func m403DrainLifecycleDNS(t *testing.T, config *m303Fixture, f *m403Fixture) {
	t.Helper()
	f.dns.now = config.f.now
	f.drain(t)
}

func TestM403LifecycleRealMembersAndReadbackRNode0203(t *testing.T) {
	runM403Lifecycle(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403Lifecycle(t *testing.T, c *ent.Client, driver string) {
	config, f, life, events := m403LifecycleFixture(t, c, driver)
	ctx := f.dns.ctx
	input := m403Input(f.nodes[0], "DEFAULT", false)
	f.save(t, input)
	m403DrainLifecycleDNS(t, config, f)
	m307Apply(t, config)
	original := c.LineMember.Query().OnlyX(ctx)
	n := c.Node.GetX(ctx, config.id)
	_, e := life.Start(ctx, biz.NodeLifecycleInput{NodeID: config.id, Revision: n.Revision, Action: biz.NodeDisable})
	require.NoError(t, e)
	m307Run(t, config, life, true)
	require.Empty(t, *events, "revocation waits for provider readback")
	op, e := life.Get(ctx, config.id)
	require.NoError(t, e)
	require.Equal(t, "WITHDRAW_DNS", op.Stage)
	require.Len(t, op.MemberSnapshot, 1)
	require.Equal(t, original.ID, op.MemberSnapshot[0].ID)
	require.Equal(t, "line", op.MemberSnapshot[0].Source)
	// Lost deletion response is not a confirmed withdrawal and must not revoke keys.
	f.dns.provider.loseDelete = true
	f.dns.now = config.f.now
	job := f.dns.claim(t)
	require.Error(t, f.dns.run(t, job))
	require.Empty(t, f.dns.provider.rows)
	m307Run(t, config, life, true)
	require.Empty(t, *events)
	config.f.now = config.f.now.Add(time.Minute + time.Second)
	m403DrainLifecycleDNS(t, config, f)
	require.Equal(t, 1, f.dns.provider.deletes, "readback recovery does not repeat DELETE")
	m307Run(t, config, life, false)
	require.Equal(t, []string{"revoke"}, *events)
	require.Equal(t, nodelifecycleoperation.StatusDONE, c.NodeLifecycleOperation.GetX(ctx, op.ID).Status)
	_, e = f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: f.group.Revision})
	require.Error(t, e, "U-061 prevents removal while disabled")
	n = c.Node.GetX(ctx, config.id)
	enable := biz.NodeLifecycleInput{NodeID: n.ID, Revision: n.Revision, Action: biz.NodeEnable}
	_, e = life.Start(ctx, enable)
	require.NoError(t, e)
	m307Run(t, config, life, true)
	require.Equal(t, []string{"revoke"}, *events, "full configuration is applied before a fresh key")
	m307Apply(t, config)
	m307Run(t, config, life, true)
	require.Equal(t, []string{"revoke", "ensure"}, *events)
	m403DrainLifecycleDNS(t, config, f)
	m307Run(t, config, life, false)
	require.Len(t, f.dns.provider.rows, 1)
	require.Equal(t, original.ID, c.LineMember.Query().OnlyX(ctx).ID)
	require.Equal(t, original.Weight, c.LineMember.Query().OnlyX(ctx).Weight)
	_, e = life.Start(ctx, enable)
	require.NoError(t, e)
	require.Equal(t, []string{"revoke", "ensure"}, *events, "idempotent enable consumes snapshot once")
	input.Role = pb.LineMemberRole_LINE_MEMBER_ROLE_BACKUP.Enum()
	f.save(t, input)
	m403DrainLifecycleDNS(t, config, f)
	n = c.Node.GetX(ctx, config.id)
	_, e = life.Start(ctx, biz.NodeLifecycleInput{NodeID: n.ID, Revision: n.Revision, Action: biz.NodeDelete})
	require.NoError(t, e)
	m307Run(t, config, life, true)
	require.Nil(t, c.Node.GetX(ctx, n.ID).DeletedAt)
	m403DrainLifecycleDNS(t, config, f)
	m307Run(t, config, life, false)
	require.NotNil(t, c.Node.GetX(ctx, n.ID).DeletedAt)
	require.Zero(t, c.LineMember.Query().CountX(ctx))
	require.NotNil(t, c.NodeAgent.Query().Where(nodeagent.NodeIDEQ(n.ID)).OnlyX(ctx).CredentialRevokedAt)
	require.Empty(t, f.dns.provider.rows)
	require.Positive(t, c.NodeConfigVersion.Query().CountX(ctx))
}

func TestM403ReplacementMappingAndPublicationU045(t *testing.T) {
	runM403Replacement(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403Replacement(t *testing.T, c *ent.Client, driver string) {
	config, f, life, events := m403LifecycleFixture(t, c, driver)
	ctx := f.dns.ctx
	main, extra := m403Input(f.nodes[0], "DEFAULT", false), m403Input(f.nodes[0], "DEFAULT", true)
	extra.NodeIpId = f.ip.ID
	f.save(t, main, extra)
	m403DrainLifecycleDNS(t, config, f)
	m307Apply(t, config)
	request := config.f.request(t, "R")
	request.MainIp = "192.0.2.31"
	target, e := config.f.agents.RegisterAgent(ctx, request)
	require.NoError(t, e)
	targetInventory, e := config.r.Store.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: target, Revision: c.Node.GetX(ctx, target).Revision, Ips: []string{"192.0.2.21"}})
	require.NoError(t, e)
	additional := targetInventory.AdditionalIps[0]
	old := c.Node.GetX(ctx, config.id)
	next := c.Node.GetX(ctx, target)
	in := biz.NodeLifecycleInput{NodeID: target, Revision: next.Revision, OldNodeID: old.ID, OldRevision: old.Revision, AreaID: next.AreaID, Type: "L1", Action: biz.NodeReplace}
	asL2 := in
	asL2.Type = "L2"
	_, e = life.Start(ctx, asL2)
	require.Equal(t, "NODE_LINE_MEMBER", kerrors.Reason(e), "R-L2-04: an L2 node cannot take over a line member")
	require.Zero(t, f.dns.provider.deletes)
	_, e = life.Start(ctx, in)
	require.Error(t, e, "referenced additional IP requires explicit mapping before DNS withdrawal")
	require.Len(t, f.dns.provider.rows, 1, "backup is not published while primary is available")
	in.IPMappings = []biz.NodeIPMapping{{OldNodeIPID: f.ip.ID, NewNodeIPID: additional.Id}}
	collision, e := c.LineMember.Create().SetLineGroupID(f.group.Id).SetNodeID(target).SetIPSnapshot(next.MainIP).SetDNSLine("DEFAULT").Save(ctx)
	require.NoError(t, e)
	_, e = life.Start(ctx, in)
	require.Error(t, e, "a target membership conflict rejects the whole replacement")
	require.Equal(t, node.StatusENABLED, c.Node.GetX(ctx, old.ID).Status)
	require.Equal(t, 0, f.dns.provider.deletes)
	require.NoError(t, c.LineMember.DeleteOne(collision).Exec(ctx))
	_, e = life.Start(ctx, in)
	require.NoError(t, e)
	m307Run(t, config, life, true)
	m403DrainLifecycleDNS(t, config, f)
	m307Run(t, config, life, true)
	require.Empty(t, f.dns.provider.rows)
	require.Empty(t, *events, "source keys remain until target full config/key/DNS converge")
	config.id = target
	m307Apply(t, config)
	m307Run(t, config, life, true)
	require.Equal(t, []string{"ensure"}, *events)
	m403DrainLifecycleDNS(t, config, f)
	m307Run(t, config, life, false)
	require.Equal(t, []string{"ensure", "revoke"}, *events)
	require.NotNil(t, c.Node.GetX(ctx, old.ID).DeletedAt)
	rows := c.LineMember.Query().Where(linemember.NodeIDEQ(target)).AllX(ctx)
	require.Len(t, rows, 2)
	for _, m := range rows {
		if m.NodeIPID == 0 {
			require.Equal(t, next.MainIP, m.IPSnapshot)
			require.Equal(t, "PRIMARY", string(m.Role))
		} else {
			require.Equal(t, additional.Id, m.NodeIPID)
			require.Equal(t, "192.0.2.21", m.IPSnapshot)
			require.Equal(t, "BACKUP", string(m.Role))
		}
	}
	require.Len(t, f.dns.provider.rows, 1)
	for _, record := range f.dns.provider.rows {
		require.Equal(t, []string{next.MainIP}, record.Values)
	}
}
