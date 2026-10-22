package data

import (
	"context"
	"errors"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
)

type m307Keys struct {
	events *[]string
	fail   bool
}

func (k *m307Keys) Ensure(context.Context, uint64, uint64) error {
	*k.events = append(*k.events, "ensure")
	if k.fail {
		return errors.New("TEST ONLY ES unavailable")
	}
	return nil
}
func (k *m307Keys) Revoke(context.Context, uint64) error {
	*k.events = append(*k.events, "revoke")
	if k.fail {
		return errors.New("TEST ONLY ES unavailable")
	}
	return nil
}

type m307References struct {
	events       *[]string
	snapshot     []biz.NodeLifecycleMember
	failWithdraw bool
	conflict     bool
	restores     int
	transfers    int
}

func (r *m307References) Capture(context.Context, *ent.Client, *ent.Node, []*ent.NodeIP) ([]biz.NodeLifecycleMember, error) {
	return r.snapshot, nil
}
func (r *m307References) ValidateReplacement(context.Context, *ent.Client, *ent.Node, *ent.Node, []biz.NodeLifecycleMember, map[uint64]uint64) error {
	if r.conflict {
		return biz.LifecycleError("MEMBER_CONFLICT")
	}
	return nil
}
func (r *m307References) RestoreMembers(context.Context, *ent.Client, uint64, []biz.NodeLifecycleMember) error {
	r.restores++
	*r.events = append(*r.events, "members")
	return nil
}
func (r *m307References) TransferMembers(context.Context, *ent.Client, uint64, uint64, []biz.NodeLifecycleMember, map[uint64]uint64) error {
	r.transfers++
	*r.events = append(*r.events, "transfer")
	return nil
}
func (r *m307References) Withdraw(context.Context, uint64, *ent.Node, []*ent.NodeIP, []biz.NodeLifecycleMember) error {
	*r.events = append(*r.events, "withdraw")
	if r.failWithdraw {
		return errors.New("TEST ONLY provider readback not confirmed")
	}
	return nil
}
func (r *m307References) RestoreDNS(context.Context, uint64, *ent.Node, []*ent.NodeIP, []biz.NodeLifecycleMember) error {
	*r.events = append(*r.events, "dns")
	return nil
}
func (r *m307References) DeleteMonitorTargets(context.Context, *ent.Client, uint64) error {
	*r.events = append(*r.events, "monitor")
	return nil
}
func m307Next(t *testing.T, f *m303Fixture) *biz.TaskJob {
	t.Helper()
	f.f.now = f.f.now.Add(2 * time.Second)
	op, e := f.r.Store.client.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.StatusNEQ(nodelifecycleoperation.StatusDONE)).Order(nodelifecycleoperation.ByID()).First(t.Context())
	require.NoError(t, e)
	task, e := f.r.Store.client.Outbox.Get(t.Context(), op.TaskID)
	require.NoError(t, e)
	if task.NextAttemptAt.After(f.f.now) {
		f.f.now = task.NextAttemptAt.Add(time.Second)
	}
	job, e := f.r.System.ClaimTask(t.Context(), f.f.now, []string{biz.NodeLifecycleTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	return job
}
func m307Run(t *testing.T, f *m303Fixture, r *NodeLifecycleRepo, wait bool) {
	t.Helper()
	job := m307Next(t, f)
	e := r.Execute(t.Context(), job)
	if wait {
		var d *biz.TaskDeferred
		require.ErrorAs(t, e, &d)
	} else {
		require.NoError(t, e)
	}
	require.NoError(t, f.r.System.FinishTask(t.Context(), job, f.f.now, e, ""))
}
func m307Apply(t *testing.T, f *m303Fixture) {
	t.Helper()
	version := f.run(t)
	for range 8 {
		s, e := configStateRow(t.Context(), f.c, f.id, false)
		require.NoError(t, e)
		if s.BuiltGeneration >= s.RequestedGeneration {
			break
		}
		version = f.run(t)
	}
	download, e := f.r.Download(t.Context(), f.id, version)
	require.NoError(t, e)
	clear(download.Content)
	require.NoError(t, f.r.Result(t.Context(), f.id, &agentpb.ConfigResultRequest{Version: version, Status: "APPLIED"}))
}
func TestM307InitializeDisableEnableDeleteDurableSequence(t *testing.T) {
	runM307Lifecycle(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM307Lifecycle(t *testing.T, c *ent.Client, driver string) {
	ctx := t.Context()
	f := m303Repository(t, c, driver)
	events := []string{}
	keys := &m307Keys{events: &events}
	refs := &m307References{events: &events}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, keys)
	r.References = refs
	require.NoError(t, c.Node.UpdateOneID(f.id).SetStatus(node.StatusPENDING_INIT).ClearType().Exec(ctx))
	n := c.Node.GetX(ctx, f.id)
	in := biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeInitialize, AreaID: n.AreaID, Type: "L1"}
	op, e := r.Start(ctx, in)
	require.NoError(t, e)
	again, e := r.Start(ctx, in)
	require.NoError(t, e)
	require.Equal(t, op.ID, again.ID)
	require.Equal(t, 1, c.NodeLifecycleOperation.Query().CountX(ctx))
	require.Equal(t, 1, c.SystemTask.Query().CountX(ctx))
	_, e = f.r.Store.Update(ctx, &pb.UpdateNodeRequest{Id: f.id, Revision: c.Node.GetX(ctx, f.id).Revision, Data: &pb.Node{}, UpdateMask: m301Mask("remark")})
	require.Error(t, e, "active lifecycle fences node/IP changes")
	m307Run(t, f, r, true)
	require.Equal(t, []string{"members"}, events, "ES key/DNS await actual APPLIED")
	op, e = r.Get(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "SYNC_CONFIG", op.Stage)
	require.Equal(t, nodelifecycleoperation.StatusWAITING, op.Status)
	allowed, e := nodeAllowsTasks(ctx, c, f.id)
	require.NoError(t, e)
	require.False(t, allowed)
	m307Apply(t, f)
	m307Run(t, f, r, false)
	require.Equal(t, []string{"members", "ensure", "dns"}, events)
	op, e = r.Get(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, nodelifecycleoperation.StatusDONE, op.Status)
	require.Equal(t, 1, refs.restores)
	// R-NODE-02: block config/tasks before attempting provider readback; ES revocation follows confirmation.
	refs.snapshot = []biz.NodeLifecycleMember{{ID: 1, NodeIPID: 0, Address: n.MainIP}}
	refs.failWithdraw = true
	current := c.Node.GetX(ctx, f.id)
	_, e = r.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: current.Revision, Action: biz.NodeDisable})
	require.NoError(t, e)
	version, e := f.f.agents.DesiredVersion(ctx, f.id)
	require.NoError(t, e)
	require.Zero(t, version)
	require.NoError(t, f.f.agents.HeartbeatAgent(ctx, f.id, m302Heartbeat()), "disabled node still reports recovery heartbeat")
	job := m307Next(t, f)
	e = r.Execute(ctx, job)
	require.Error(t, e)
	require.Equal(t, "withdraw", events[len(events)-1])
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, e, ""))
	require.Nil(t, c.NodeAgent.Query().OnlyX(ctx).CredentialRevokedAt)
	refs.failWithdraw = false
	m307Run(t, f, r, false)
	require.Equal(t, []string{"withdraw", "revoke"}, events[len(events)-2:])
	require.Equal(t, node.StatusDISABLED, c.Node.GetX(ctx, f.id).Status)
	// R-NODE-02: enable restores the single saved snapshot, full sync, fresh key, then DNS exactly once.
	current = c.Node.GetX(ctx, f.id)
	enable := biz.NodeLifecycleInput{NodeID: f.id, Revision: current.Revision, Action: biz.NodeEnable}
	_, e = r.Start(ctx, enable)
	require.NoError(t, e)
	m307Run(t, f, r, true)
	m307Apply(t, f)
	m307Run(t, f, r, false)
	require.Equal(t, 2, refs.restores)
	require.Equal(t, []string{"members", "ensure", "dns"}, events[len(events)-3:])
	_, e = r.Start(ctx, enable)
	require.NoError(t, e)
	require.Equal(t, 2, refs.restores)
	// R-NODE-03: ES/DNS failures retain Agent credential and the counted node; completed deletion is soft.
	current = c.Node.GetX(ctx, f.id)
	deletion := biz.NodeLifecycleInput{NodeID: f.id, Revision: current.Revision, Action: biz.NodeDelete}
	_, e = r.Start(ctx, deletion)
	require.NoError(t, e)
	require.Nil(t, c.Node.GetX(ctx, f.id).DeletedAt)
	require.Equal(t, 1, c.Node.Query().CountX(ctx))
	m307Run(t, f, r, false)
	require.NotNil(t, c.Node.GetX(ctx, f.id).DeletedAt)
	require.NotNil(t, c.NodeAgent.Query().OnlyX(ctx).CredentialRevokedAt)
	require.Error(t, f.f.agents.HeartbeatAgent(ctx, f.id, m302Heartbeat()))
	require.Positive(t, c.NodeConfigVersion.Query().CountX(ctx))
	require.Positive(t, c.Outbox.Query().CountX(ctx))
	op, e = r.Get(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "DONE", op.Stage)
	require.Equal(t, []string{"withdraw", "revoke", "monitor"}, events[len(events)-3:])
	count := c.NodeLifecycleOperation.Query().CountX(ctx)
	same, e := r.Start(ctx, deletion)
	require.NoError(t, e)
	require.Equal(t, op.ID, same.ID)
	require.Equal(t, count, c.NodeLifecycleOperation.Query().CountX(ctx), "lost final delete response reuses the original operation")
}
func TestM307U045ReplacementPreflightAtomicAndRevalidation(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	events := []string{}
	refs := &m307References{events: &events}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, &m307Keys{events: &events})
	r.References = refs
	old, e := f.r.Store.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: f.id, Revision: c.Node.GetX(ctx, f.id).Revision, Ips: []string{"192.0.2.31"}})
	require.NoError(t, e)
	newID, e := f.f.agents.RegisterAgent(ctx, f.f.request(t, "N"))
	require.NoError(t, e)
	target, e := f.r.Store.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: newID, Revision: 1, Ips: []string{"192.0.2.41"}})
	require.NoError(t, e)
	refs.snapshot = []biz.NodeLifecycleMember{{ID: 1, NodeIPID: 0}, {ID: 2, NodeIPID: old.AdditionalIps[0].Id, Role: "BACKUP", Weight: 4, Enabled: true}, {ID: 3, NodeIPID: old.AdditionalIps[0].Id, DNSLine: "other"}}
	in := biz.NodeLifecycleInput{NodeID: newID, Revision: target.Revision, OldNodeID: old.Id, OldRevision: old.Revision, AreaID: target.GetAreaId(), Type: "L1", Action: biz.NodeReplace}
	_, e = r.Start(ctx, in)
	require.Error(t, e)
	require.Zero(t, c.NodeLifecycleOperation.Query().CountX(ctx))
	require.Empty(t, events)
	require.Equal(t, node.StatusENABLED, c.Node.GetX(ctx, old.Id).Status)
	in.IPMappings = []biz.NodeIPMapping{{OldNodeIPID: old.AdditionalIps[0].Id, NewNodeIPID: target.AdditionalIps[0].Id}}
	refs.conflict = true
	_, e = r.Start(ctx, in)
	require.Error(t, e)
	require.Zero(t, c.NodeLifecycleOperation.Query().CountX(ctx))
	require.Empty(t, events)
	refs.conflict = false
	op, e := r.Start(ctx, in)
	require.NoError(t, e)
	require.Equal(t, op.ID, c.Node.GetX(ctx, old.Id).LifecycleOperationID)
	// U-045 revalidation occurs before DNS withdrawal, even if a future reference changed outside the inventory API.
	refs.conflict = true
	job := m307Next(t, f)
	e = r.Execute(ctx, job)
	require.Error(t, e)
	require.Empty(t, events)
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, e, ""))
	refs.conflict = false
	m307Run(t, f, r, true)
	require.Equal(t, []string{"withdraw", "transfer"}, events)
	require.Equal(t, 1, refs.transfers)
	f.id = newID
	m307Apply(t, f)
	m307Run(t, f, r, false)
	require.NotNil(t, c.Node.GetX(ctx, old.Id).DeletedAt)
	require.Nil(t, c.Node.GetX(ctx, newID).DeletedAt)
	require.Equal(t, []string{"withdraw", "transfer", "ensure", "dns", "revoke", "monitor"}, events)
	require.Equal(t, 1, refs.transfers)
	stored, e := r.Get(ctx, newID)
	require.NoError(t, e)
	require.Equal(t, target.AdditionalIps[0].Id, stored.MemberSnapshot[1].NodeIPID)
	require.Equal(t, target.AdditionalIps[0].Ip, stored.MemberSnapshot[1].Address)
	require.Equal(t, "BACKUP", stored.MemberSnapshot[1].Role)
	require.Equal(t, uint32(4), stored.MemberSnapshot[1].Weight)
}
func TestM307NoAdapterRefusesActualReferenceTablesAndLease(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	events := []string{}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, &m307Keys{events: &events})
	added, e := f.r.Store.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: f.id, Revision: c.Node.GetX(ctx, f.id).Revision, Ips: []string{"192.0.2.89"}})
	require.NoError(t, e)
	require.Len(t, added.AdditionalIps, 1)
	ip := added.AdditionalIps[0]
	_, e = c.ExecContext(ctx, "CREATE TABLE cdn_dns_test_reference (node_id bigint NOT NULL)")
	require.NoError(t, e)
	_, e = c.ExecContext(ctx, "INSERT INTO cdn_dns_test_reference VALUES (?)", f.id)
	require.NoError(t, e)
	// R-NODE-04: actual reference table data without its domain adapter blocks IP removal.
	require.Error(t, f.r.Store.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: f.id, Id: ip.Id, Revision: ip.Revision}))
	require.Equal(t, ip.Ip, c.NodeIP.GetX(ctx, ip.Id).IP, "blocked deletion leaves the real additional IP intact")
	n := c.Node.GetX(ctx, f.id)
	_, e = r.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeDisable})
	require.Error(t, e)
	require.Equal(t, node.StatusENABLED, c.Node.GetX(ctx, f.id).Status)
	require.Empty(t, events)
	_, e = c.ExecContext(ctx, "DELETE FROM cdn_dns_test_reference")
	require.NoError(t, e)
	require.NoError(t, f.r.Store.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: f.id, Id: ip.Id, Revision: ip.Revision}), "cleared actual references allow deletion")
	_, e = c.NodeIP.Get(ctx, ip.Id)
	require.True(t, ent.IsNotFound(e))
	n = c.Node.GetX(ctx, f.id)
	op, e := r.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeDisable})
	require.NoError(t, e)
	job := m307Next(t, f)
	require.NoError(t, c.Outbox.UpdateOneID(job.ID).AddRevision(1).Exec(ctx))
	require.Error(t, r.Execute(ctx, job))
	require.Empty(t, events)
	require.Equal(t, "PREPARE", c.NodeLifecycleOperation.GetX(ctx, op.ID).Stage)
}
func TestM307DependencyWaitPreservesActualFailureDeadline(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	events := []string{}
	keys := &m307Keys{events: &events, fail: true}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, keys)
	n := c.Node.GetX(ctx, f.id)
	_, e := r.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeDisable})
	require.NoError(t, e)
	job := m307Next(t, f)
	e = r.Execute(ctx, job)
	require.Error(t, e)
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, e, ""))
	first := c.Outbox.GetX(ctx, job.ID).FirstFailedAt
	require.NotNil(t, first)
	failures := c.SystemTask.GetX(ctx, job.ID).Failures
	job = m307Next(t, f)
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, &biz.TaskDeferred{Reason: "CONFIG_NOT_APPLIED"}, ""))
	require.Equal(t, *first, *c.Outbox.GetX(ctx, job.ID).FirstFailedAt)
	require.Equal(t, failures, c.SystemTask.GetX(ctx, job.ID).Failures)
	taskID := job.ID
	f.f.now = first.Add(25 * time.Hour)
	job, e = f.r.System.ClaimTask(ctx, f.f.now, []string{biz.NodeLifecycleTask})
	require.NoError(t, e)
	require.Nil(t, job)
	require.Equal(t, outbox.StatusFAILED, c.Outbox.GetX(ctx, taskID).Status)
}

func TestM307CapacityCountsPendingDisabledDeletingAndReadonlyFence(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	events := []string{}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, &m307Keys{events: &events})
	require.NoError(t, c.Node.UpdateOneID(f.id).SetStatus(node.StatusPENDING_INIT).ClearType().Exec(ctx))
	// R-LIC-06 / R-NODE-06: all retained inventory counts, regardless of pending/disabled/deleting state.
	extra, e := c.Node.Create().SetAreaID(f.f.area).SetMainIP("192.0.2.80").SetStatus(node.StatusDISABLED).Save(ctx)
	require.NoError(t, e)
	third, e := c.Node.Create().SetAreaID(f.f.area).SetMainIP("192.0.2.81").SetStatus(node.StatusDELETING).Save(ctx)
	require.NoError(t, e)
	n := c.Node.GetX(ctx, f.id)
	in := biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeInitialize, AreaID: n.AreaID, Type: "L1"}
	_, e = r.Start(ctx, in)
	require.Error(t, e)
	require.Zero(t, c.NodeLifecycleOperation.Query().CountX(ctx))
	require.Equal(t, node.StatusDISABLED, c.Node.GetX(ctx, extra.ID).Status, "降额不自动删停")
	require.NoError(t, c.Node.UpdateOneID(third.ID).SetDeletedAt(f.f.now).Exec(ctx))
	_, e = r.Start(ctx, in)
	require.NoError(t, e, "equal-to-limit initialization of an already counted node must pass")
	job := m307Next(t, f)
	f.f.now = f.f.now.Add(73 * time.Hour)
	require.NoError(t, c.Outbox.UpdateOneID(job.ID).SetLeaseUntil(f.f.now.Add(time.Minute)).Exec(biz.WithTaskLifecycle(ctx)))
	e = r.Execute(ctx, job)
	require.True(t, biz.IsLicenseReadOnly(e))
	require.Empty(t, events)
	require.Equal(t, "PREPARE", c.NodeLifecycleOperation.Query().OnlyX(ctx).Stage)
}

func TestM307CancelledOperationResumesSameCheckpointAndSnapshot(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	events := []string{}
	refs := &m307References{events: &events}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, &m307Keys{events: &events})
	r.References = refs
	n := c.Node.GetX(ctx, f.id)
	op, e := r.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeDisable})
	require.NoError(t, e)
	task := c.Outbox.GetX(ctx, op.TaskID)
	_, e = f.r.System.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: task.ID, Revision: task.Revision})
	require.NoError(t, e)
	require.Equal(t, outbox.StatusCANCELLED, c.Outbox.GetX(ctx, task.ID).Status)
	resumed, e := r.Resume(ctx, f.id, op.ID)
	require.NoError(t, e)
	require.Equal(t, op.ID, resumed.ID)
	require.NotEqual(t, task.ID, resumed.TaskID)
	require.Equal(t, 1, c.NodeLifecycleOperation.Query().CountX(ctx))
	require.Empty(t, events)
	require.Equal(t, outbox.StatusCANCELLED, c.Outbox.GetX(ctx, task.ID).Status, "terminal task remains immutable")
	_, e = r.Resume(ctx, f.id+1, op.ID)
	require.Error(t, e)
	_, e = r.Resume(ctx, f.id, op.ID+1)
	require.Error(t, e)
	m307Run(t, f, r, false)
	require.Equal(t, []string{"withdraw", "revoke"}, events)
	done, e := r.Resume(ctx, f.id, op.ID)
	require.NoError(t, e)
	require.Equal(t, nodelifecycleoperation.StatusDONE, done.Status)
}

type m307Firewall struct {
	fail  bool
	calls int
}

func (f *m307Firewall) Sync(context.Context) error {
	f.calls++
	if f.fail {
		return errors.New("TEST ONLY firewall readback not confirmed")
	}
	return nil
}
func TestM307DeletionRetainsCapacityUntilFirewallConfirmation(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	events := []string{}
	r := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, &m307Keys{events: &events})
	firewall := &m307Firewall{fail: true}
	r.Firewall = firewall
	n := c.Node.GetX(ctx, f.id)
	op, e := r.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeDelete})
	require.NoError(t, e)
	job := m307Next(t, f)
	e = r.Execute(ctx, job)
	require.Error(t, e)
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, e, ""))
	require.Nil(t, c.Node.GetX(ctx, f.id).DeletedAt, "U-033: deletion waiting on firewall still consumes capacity")
	require.NotNil(t, c.NodeAgent.Query().OnlyX(ctx).CredentialRevokedAt)
	require.Equal(t, "COMPLETE", c.NodeLifecycleOperation.GetX(ctx, op.ID).Stage)
	firewall.fail = false
	m307Run(t, f, r, false)
	require.NotNil(t, c.Node.GetX(ctx, f.id).DeletedAt)
	require.Equal(t, "DONE", c.NodeLifecycleOperation.GetX(ctx, op.ID).Stage)
	require.Equal(t, 2, firewall.calls)
}
