package data

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/enttest"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// R-L2-04: lines publish their members to visitors and an L2 node only answers
// L1 nodes, so a node is never both.
func TestRL204LineMembersAreNeverL2(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM403(t, c, "sqlite3")
	ctx := f.dns.ctx
	update := func(id uint64, data *pb.Node, path string) error {
		_, e := f.dns.repo.Nodes.Update(ctx, &pb.UpdateNodeRequest{Id: id, Revision: c.Node.GetX(ctx, id).Revision, Data: data, UpdateMask: m301Mask(path)})
		return e
	}
	toL2 := &pb.Node{Type: trans.Ptr(pb.NodeType_NODE_TYPE_L2)}
	member, outside := f.nodes[0].ID, f.nodes[1].ID
	f.save(t, m403Input(f.nodes[0], "DEFAULT", false))

	require.Equal(t, "NODE_LINE_MEMBER", kerrors.Reason(update(member, toL2, "type")))
	require.Equal(t, node.TypeL1, *c.Node.GetX(ctx, member).Type)
	require.NoError(t, update(member, &pb.Node{Name: trans.Ptr("FAKE_M403 renamed")}, "name"))

	// The page only offers nodes that can actually join.
	offered := func() map[uint64]bool {
		config, e := f.lines.Configuration(ctx, f.group.Id)
		require.NoError(t, e)
		nodes := map[uint64]bool{}
		for _, candidate := range config.Candidates {
			nodes[candidate.NodeId] = true
		}
		return nodes
	}
	require.True(t, offered()[outside])
	require.NoError(t, update(outside, toL2, "type"))
	require.False(t, offered()[outside])
	require.True(t, offered()[member])
	g, e := f.lines.Get(ctx, f.group.Id)
	require.NoError(t, e)
	_, e = f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: g.Id, Revision: g.Revision, Members: []*pb.LineMemberInput{
		m403Input(f.nodes[0], "DEFAULT", false), m403Input(f.nodes[1], "DEFAULT", false),
	}})
	require.Equal(t, "LINE_L2_NODE", kerrors.Reason(e))
	require.Equal(t, 1, c.LineMember.Query().CountX(ctx))

	// A pair that already overlaps (saved before this rule) can still be taken apart.
	require.NoError(t, c.Node.UpdateOneID(member).SetType(node.TypeL2).Exec(ctx))
	f.save(t, m403Input(f.nodes[0], "DEFAULT", false))
	f.save(t)
	require.Zero(t, c.LineMember.Query().CountX(ctx))
}
