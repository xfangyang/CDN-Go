package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/monitorpolicy"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"testing"
)

// R-MON-05/U-063: an IP fault is isolated; fallback resets counters but retains reasons.
func TestM405IPIsolationFallbackAndLifecycleReferences(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	require.True(t, f.target(t).AvailabilityPaused)
	policy := proto.Clone(f.policy).(*pb.MonitorPolicy)
	policy.Id = 0
	policy.Revision = 0
	policy.CreatedAt = nil
	policy.UpdatedAt = nil
	policy.Scope = trans.Ptr("NODE")
	policy.NodeIpId = nil
	policy.Name = trans.Ptr("FAKE M405 fallback")
	fallback, e := f.repo.CreatePolicy(f.ctx(), &pb.CreateMonitorPolicyRequest{Data: policy})
	require.NoError(t, e)
	main := f.target(t)
	require.True(t, main.AvailabilityPaused)
	require.Zero(t, main.ConsecutiveFailures)
	other, e := c.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(main.NodeID), monitortarget.NodeIPIDEQ(f.line.ip.ID), monitortarget.DeletedAtIsNil()).Only(f.ctx())
	require.NoError(t, e)
	require.False(t, other.AvailabilityPaused)
	f.line.save(t, &pb.LineMemberInput{NodeId: main.NodeID, DnsLine: "DEFAULT"}, &pb.LineMemberInput{NodeId: main.NodeID, NodeIpId: f.line.ip.ID, DnsLine: "DEFAULT"})
	routeCtx := context.WithValue(f.ctx(), monitorRoutingKey{}, map[uint64]bool{main.ID: true})
	members, e := f.repo.Lines.Members(routeCtx, c, f.line.group.Id, 0)
	require.NoError(t, e)
	require.Len(t, members, 2)
	for _, m := range members {
		if m.NodeIPID == 0 {
			require.False(t, m.Available)
		} else {
			require.True(t, m.Available)
		}
	}
	p, e := f.repo.GetPolicy(f.ctx(), f.policy.Id)
	require.NoError(t, e)
	require.NoError(t, f.repo.DeletePolicy(f.ctx(), p.Id, p.Revision))
	main = f.target(t)
	require.Equal(t, fallback.Id, main.PolicyID)
	require.True(t, main.AvailabilityPaused)
	require.False(t, main.Withdrawn)
	// Removing an unused additional IP follows the actual NodeRepo adapter, soft-deletes only its targets.
	f.line.save(t)
	require.NoError(t, f.repo.Nodes.DeleteIP(f.ctx(), &pb.DeleteNodeIPRequest{NodeId: main.NodeID, Id: f.line.ip.ID, Revision: f.line.ip.Revision}))
	other = c.MonitorTarget.GetX(f.ctx(), other.ID)
	require.NotNil(t, other.DeletedAt)
	require.True(t, other.Withdrawn)
	require.Nil(t, f.target(t).DeletedAt)
	require.NoError(t, f.repo.Sweep(f.ctx()))
	require.Equal(t, 1, c.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(main.NodeID), monitortarget.DeletedAtIsNil()).CountX(f.ctx()))
	// DELETE in progress cannot be resurrected by the next observation sweep.
	require.NoError(t, c.Node.UpdateOneID(main.NodeID).SetStatus(node.StatusDELETING).Exec(f.ctx()))
	require.NoError(t, f.line.refs.DeleteMonitorTargets(f.ctx(), c, main.NodeID))
	require.NoError(t, f.repo.Sweep(f.ctx()))
	require.Zero(t, c.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(main.NodeID), monitortarget.DeletedAtIsNil()).CountX(f.ctx()))
	require.Zero(t, c.MonitorPolicy.Query().Where(monitorpolicy.NodeIDEQ(main.NodeID), monitorpolicy.DeletedAtIsNil()).CountX(f.ctx()))
	require.Zero(t, f.line.dns.provider.creates)
	require.Zero(t, f.line.dns.provider.deletes)
}
