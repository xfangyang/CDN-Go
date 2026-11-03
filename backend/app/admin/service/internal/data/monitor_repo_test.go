package data

import (
	agent "cdn-go/api/gen/go/cdn/agent/service/v1"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorresult"
	"cdn-go/app/admin/service/internal/data/ent/monitorround"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"testing"
	"time"
)

type m405Fixture struct {
	line     *m403Fixture
	repo     *MonitorRepo
	points   []*ent.MonitorPoint
	group    *pb.MonitorGroup
	policy   *pb.MonitorPolicy
	targetID uint64
}

func newM405(t *testing.T, c *ent.Client, driver string) *m405Fixture {
	t.Helper()
	line := newM403(t, c, driver)
	line.dns.now = time.Unix(2000000045, 0).UTC()
	repo := NewMonitorRepo(line.dns.repo.Nodes, line.dns.repo.System, line.lines)
	line.refs.Monitors = repo
	line.lines.Monitors = repo
	line.lines.MonitorAvailability = repo.RouteAvailable
	line.dns.repo.MonitorGuard = repo.GuardDNS
	line.dns.repo.MonitorReadback = repo.ConfirmDNSReadback
	f := &m405Fixture{line: line, repo: repo}
	var e error
	f.group, e = repo.CreateGroup(line.dns.ctx, &pb.CreateMonitorGroupRequest{Data: &pb.MonitorGroup{Name: trans.Ptr("FAKE_M405 arbitrary label"), MinimumValidPoints: trans.Ptr(uint32(3)), FailureRatio: trans.Ptr(0.5)}})
	require.NoError(t, e)
	for range 3 {
		p, e := repo.CreatePoint(line.dns.ctx, &pb.CreateMonitorPointRequest{Data: &pb.MonitorPoint{Name: trans.Ptr("FAKE_M405 point"), Enabled: trans.Ptr(true), GroupIds: []uint64{f.group.Id}, HeartbeatIntervalSeconds: trans.Ptr(uint32(15)), PollIntervalSeconds: trans.Ptr(uint32(1)), RequestTimeoutMs: trans.Ptr(uint32(5000)), Concurrency: trans.Ptr(uint32(4))}})
		require.NoError(t, e)
		row, e := c.MonitorPoint.UpdateOneID(p.Id).SetCredentialHash("FAKE_M405_HASH").SetCredentialCiphertext("FAKE_M405_TEST_ONLY_NOT_USED_FOR_AUTH").SetLastHeartbeatAt(line.dns.now).Save(line.dns.ctx)
		require.NoError(t, e)
		f.points = append(f.points, row)
	}
	f.policy, e = repo.CreatePolicy(line.dns.ctx, &pb.CreateMonitorPolicyRequest{Data: &pb.MonitorPolicy{Name: trans.Ptr("FAKE_M405 policy"), Scope: trans.Ptr("IP"), NodeId: trans.Ptr(line.nodes[0].ID), NodeIpId: trans.Ptr(uint64(0)), Enabled: trans.Ptr(true), Protocol: trans.Ptr("HTTP"), Port: trans.Ptr(uint32(80)), Path: trans.Ptr("/ready"), Host: trans.Ptr("fixture.test"), ExpectedStatus: trans.Ptr(uint32(200)), TimeoutMs: trans.Ptr(uint32(1000)), IntervalSeconds: trans.Ptr(uint32(60)), ConsecutiveThreshold: trans.Ptr(uint32(2)), Action: trans.Ptr("PAUSE"), GroupIds: []uint64{f.group.Id}}})
	require.NoError(t, e)
	target, e := c.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(line.nodes[0].ID), monitortarget.NodeIPIDEQ(0)).Only(line.dns.ctx)
	require.NoError(t, e)
	f.targetID = target.ID
	return f
}
func (f *m405Fixture) now() time.Time       { return f.line.dns.now }
func (f *m405Fixture) ctx() context.Context { return f.line.dns.ctx }
func (f *m405Fixture) next(t *testing.T) {
	t.Helper()
	start, _ := biz.MonitorSlot(f.now(), 60)
	f.line.dns.now = start.Add(61 * time.Second)
	for _, p := range f.points {
		_, e := f.repo.Heartbeat(f.ctx(), p.ID, &wire.HeartbeatRequest{MonitorVersion: "FAKE_M405_1.0", Capabilities: []string{"monitor-v1"}})
		require.NoError(t, e)
	}
}
func (f *m405Fixture) assignment(t *testing.T) *wire.Assignment {
	t.Helper()
	response, e := f.repo.Targets(f.ctx(), f.points[0].ID)
	require.NoError(t, e)
	require.Len(t, response.Assignments, 1)
	return response.Assignments[0]
}
func (f *m405Fixture) report(t *testing.T, a *wire.Assignment, index int, success bool) *wire.ResultsResponse {
	t.Helper()
	v := &wire.ProbeResult{TargetId: a.TargetId, RoundId: a.RoundId, TargetVersion: a.TargetVersion, PolicyVersion: a.PolicyVersion, AssignmentVersion: a.AssignmentVersion, Success: success, LatencyMs: 1, CheckedAt: timestamppb.New(f.now())}
	if !success {
		v.ErrorCode = "PROBE_FAILED"
	}
	out, e := f.repo.Results(f.ctx(), f.points[index].ID, &wire.ResultsRequest{Results: []*wire.ProbeResult{v}})
	require.NoError(t, e)
	return out
}
func (f *m405Fixture) round(t *testing.T, success bool) *wire.Assignment {
	t.Helper()
	a := f.assignment(t)
	for i := range f.points {
		f.report(t, a, i, success)
	}
	return a
}
func (f *m405Fixture) target(t *testing.T) *ent.MonitorTarget {
	t.Helper()
	return f.repo.Nodes.client.MonitorTarget.GetX(f.ctx(), f.targetID)
}
func (f *m405Fixture) run(t *testing.T, kind string) (*biz.TaskJob, error) {
	t.Helper()
	job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{kind})
	require.NoError(t, e)
	require.NotNil(t, job)
	var runErr error
	if kind == biz.MonitorConvergeTask {
		runErr = f.repo.ExecuteConvergence(f.ctx(), job)
	} else {
		runErr = f.line.dns.repo.Execute(f.ctx(), job)
	}
	reason := ""
	var cancelled *biz.TaskCancellation
	if errors.As(runErr, &cancelled) {
		reason = cancelled.Reason
	}
	require.NoError(t, f.repo.System.FinishTask(f.ctx(), job, f.now(), runErr, reason))
	return job, runErr
}

func TestM405U063RoundsQuorumIdempotenceAndVersions(t *testing.T) {
	runM405Rounds(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405Rounds(t *testing.T, c *ent.Client, driver string) {
	f := newM405(t, c, driver)
	a := f.assignment(t)
	f.report(t, a, 0, false)
	require.Equal(t, "WAITING", f.target(t).State)
	require.Zero(t, f.target(t).ConsecutiveFailures)
	req := &wire.ResultsRequest{Results: []*wire.ProbeResult{{TargetId: a.TargetId, RoundId: a.RoundId, TargetVersion: a.TargetVersion, PolicyVersion: a.PolicyVersion, AssignmentVersion: a.AssignmentVersion, Success: false, LatencyMs: 1, CheckedAt: timestamppb.New(f.now()), ErrorCode: "PROBE_FAILED"}}}
	duplicate, e := f.repo.Results(f.ctx(), f.points[0].ID, req)
	require.NoError(t, e)
	require.Equal(t, "DUPLICATE", duplicate.Receipts[0].Status)
	conflict := proto.Clone(req).(*wire.ResultsRequest)
	conflict.Results[0].Success = true
	_, e = f.repo.Results(f.ctx(), f.points[0].ID, conflict)
	require.Error(t, e)
	require.Equal(t, 1, c.MonitorResult.Query().CountX(f.ctx()))
	for i := 1; i < 3; i++ {
		f.report(t, a, i, false)
	}
	require.Equal(t, uint32(1), f.target(t).ConsecutiveFailures)
	require.False(t, f.target(t).AvailabilityPaused)
	f.next(t)
	a = f.assignment(t)
	f.report(t, a, 0, false)
	f.line.dns.now = a.Deadline.AsTime()
	require.NoError(t, f.repo.Sweep(f.ctx()))
	require.Equal(t, "INSUFFICIENT_POINTS", f.target(t).State)
	require.Equal(t, uint32(1), f.target(t).ConsecutiveFailures)
	require.False(t, f.target(t).AvailabilityPaused)
	late := f.report(t, a, 1, false)
	require.Equal(t, "LATE", late.Receipts[0].Status)
	require.Equal(t, uint32(1), f.target(t).ConsecutiveFailures)
	f.next(t)
	a = f.assignment(t)
	p, e := f.repo.GetPolicy(f.ctx(), f.policy.Id)
	require.NoError(t, e)
	_, e = f.repo.UpdatePolicy(f.ctx(), &pb.UpdateMonitorPolicyRequest{Id: p.Id, Revision: p.Revision, Data: &pb.MonitorPolicy{Name: trans.Ptr("FAKE_M405 changed")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
	require.NoError(t, e)
	invalid := f.report(t, a, 2, false)
	require.Equal(t, "INVALIDATED", invalid.Receipts[0].Status)
	require.Zero(t, f.target(t).ConsecutiveFailures)
	require.False(t, f.target(t).AvailabilityPaused)
	require.Equal(t, 0, f.line.dns.provider.creates)
	require.Equal(t, 0, f.line.dns.provider.deletes)
	require.Greater(t, c.MonitorRound.Query().Where(monitorround.StatusEQ("INVALIDATED")).CountX(f.ctx()), 0)
	require.Equal(t, c.MonitorResult.Query().CountX(f.ctx()), c.Outbox.Query().Where(outbox.TypeEQ(biz.MonitorProjectionTask)).CountX(f.ctx()), "each durable detail has exactly one durable ES intent")
}

func TestM405RMON03To06DNSGateAndReadback(t *testing.T) {
	runM405DNSFlow(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405DNSFlow(t *testing.T, c *ent.Client, driver string) {
	f := newM405(t, c, driver)
	f.line.source.roots = []uint64{f.line.dns.root.Id}
	f.line.save(t, &pb.LineMemberInput{NodeId: f.line.nodes[0].ID, DnsLine: "DEFAULT", Role: trans.Ptr(pb.LineMemberRole_LINE_MEMBER_ROLE_PRIMARY)}, &pb.LineMemberInput{NodeId: f.line.nodes[1].ID, DnsLine: "DEFAULT", Role: trans.Ptr(pb.LineMemberRole_LINE_MEMBER_ROLE_BACKUP)})
	for {
		job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		if job == nil {
			break
		}
		require.NoError(t, f.line.dns.run(t, job))
	}
	require.Equal(t, 1, f.line.dns.provider.creates)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	require.True(t, f.target(t).AvailabilityPaused)
	require.True(t, f.target(t).Pending)
	require.False(t, f.target(t).AppliedPaused)
	job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorConvergeTask})
	require.NoError(t, e)
	require.Nil(t, job, "unconfigured gate waits before a new attempt")
	var wait *biz.TaskDeferred
	require.Equal(t, 0, f.line.dns.provider.deletes)
	setting, e := f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	require.Nil(t, setting.DnsAutoSwitchEnabled)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(true)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}}})
	require.NoError(t, e)
	f.next(t)
	f.round(t, false)
	f.line.dns.now = f.now().Add(5 * time.Second)
	_, e = f.run(t, biz.MonitorConvergeTask)
	require.ErrorAs(t, e, &wait)
	require.Equal(t, "MONITOR_DNS_READBACK_WAIT", wait.Reason)
	require.Greater(t, c.MonitorDNSFence.Query().CountX(f.ctx()), 0, "first wait committed DNS intent")
	dnsJob, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.DNSRecordTaskType})
	require.NoError(t, e)
	require.NotNil(t, dnsJob)
	setting, e = f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(false)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}}})
	require.NoError(t, e)
	e = f.line.dns.repo.Execute(f.ctx(), dnsJob)
	require.NoError(t, f.repo.System.FinishTask(f.ctx(), dnsJob, f.now(), e, ""))
	require.ErrorAs(t, e, &wait)
	require.Equal(t, "MONITOR_SWITCH_DISABLED", wait.Reason)
	require.Zero(t, f.line.dns.provider.deletes, "queued monitor effects are fenced again")
	setting, e = f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(true)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}}})
	require.NoError(t, e)
	f.next(t)
	f.round(t, false)
	f.line.dns.now = f.now().Add(5 * time.Second)
	for {
		job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		if job == nil {
			break
		}
		require.NoError(t, f.line.dns.run(t, job))
	}
	require.Equal(t, 1, f.line.dns.provider.deletes)
	require.Equal(t, 2, f.line.dns.provider.creates)
	require.True(t, f.target(t).AppliedPaused, "actual native readback publishes the applied fact")
	for range 6 {
		job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorConvergeTask})
		require.NoError(t, e)
		if job == nil {
			break
		}
		runErr := f.repo.ExecuteConvergence(f.ctx(), job)
		reason := ""
		var cancel *biz.TaskCancellation
		if errors.As(runErr, &cancel) {
			reason = cancel.Reason
		}
		require.NoError(t, f.repo.System.FinishTask(f.ctx(), job, f.now(), runErr, reason))
	}
	require.False(t, f.target(t).Pending)
	require.Equal(t, "VERIFIED", f.target(t).DNSStatus)
	f.next(t)
	f.round(t, true)
	require.True(t, f.target(t).AvailabilityPaused)
	f.next(t)
	f.round(t, true)
	require.False(t, f.target(t).AvailabilityPaused)
	require.True(t, f.target(t).Pending)
	require.Greater(t, c.MonitorSwitchLog.Query().Where(monitorswitchlog.EventEQ("RECOVERED")).CountX(f.ctx()), 0)
}

func TestM405RMON04SharedBandwidthRevocationAndSamples(t *testing.T) {
	runM405Bandwidth(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405Bandwidth(t *testing.T, c *ent.Client, driver string) {
	f := newM405(t, c, driver)
	f.round(t, true)
	_, e := f.repo.UpdateBandwidth(f.ctx(), &pb.UpdateMonitorBandwidthRequest{NodeId: f.line.nodes[0].ID, Data: &pb.MonitorBandwidth{ConsecutiveThreshold: trans.Ptr(uint32(2))}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"consecutive_threshold"}}})
	require.NoError(t, e)
	require.NoError(t, c.Node.UpdateOne(f.line.nodes[0]).SetBandwidthLimitBps(100).Exec(f.ctx()))
	sample := func(txValue float64) error {
		f.line.dns.now = f.now().Add(time.Second)
		return f.repo.observe(f.ctx(), func(ctx context.Context, tx *ent.Tx) error {
			return f.repo.BandwidthTx(ctx, tx, f.line.nodes[0].ID, &agent.HeartbeatRequest{Metrics: &agent.Metrics{BootId: "FAKE_M405_BOOT", SampledAt: timestamppb.New(f.now()), NetworkIntervalMs: 15000, NetworkSentBps: &txValue}})
		})
	}
	require.NoError(t, sample(101))
	require.False(t, f.target(t).BandwidthPaused)
	require.NoError(t, sample(101))
	require.True(t, f.target(t).BandwidthPaused)
	require.False(t, f.target(t).AvailabilityPaused)
	b, e := f.repo.GetBandwidth(f.ctx(), f.line.nodes[0].ID)
	require.NoError(t, e)
	require.True(t, b.Paused)
	require.Equal(t, uint32(2), b.ConsecutiveExceeded)
	require.NoError(t, sample(100))
	require.True(t, f.target(t).BandwidthPaused)
	require.NoError(t, sample(100))
	require.False(t, f.target(t).BandwidthPaused)
	require.NoError(t, sample(101))
	require.NoError(t, sample(101))
	require.True(t, f.target(t).BandwidthPaused)
	b, e = f.repo.GetBandwidth(f.ctx(), f.line.nodes[0].ID)
	require.NoError(t, e)
	_, e = f.repo.UpdateBandwidth(f.ctx(), &pb.UpdateMonitorBandwidthRequest{NodeId: b.NodeId, Revision: b.Revision, Data: &pb.MonitorBandwidth{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"consecutive_threshold"}}})
	require.NoError(t, e)
	require.False(t, f.target(t).BandwidthPaused)
	require.True(t, f.target(t).BandwidthRevoked)
	require.Greater(t, c.MonitorResult.Query().Where(monitorresult.ReceiptEQ("ACCEPTED")).CountX(f.ctx()), 0)
}
