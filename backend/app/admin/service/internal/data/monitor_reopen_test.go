package data

import (
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/monitorround"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
	"time"
)

// U-063: merging an editable DTO must not mutate the entity used to detect a gate transition.
func TestM405U063GateDTOBoolDoesNotAliasEntity(t *testing.T) {
	row := &ent.MonitorSetting{DNSAutoSwitchEnabled: trans.Ptr(false)}
	dto, err := monitorSettingsDTO(row)
	require.NoError(t, err)
	mergeNodeFields(dto, &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(true)}, map[string]bool{"dns_auto_switch_enabled": true})
	require.True(t, dto.GetDnsAutoSwitchEnabled())
	require.False(t, *row.DNSAutoSwitchEnabled, "the persisted pre-merge value remains available to the transition guard")
}

func TestM405U063GateTimestampTransitions(t *testing.T) {
	f := newM405(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	m405GateTimestampTransitions(t, f)
}

// U-063: nil/false to true establishes a fresh boundary; repeat true preserves it; clearing removes it.
func m405GateTimestampTransitions(t *testing.T, f *m405Fixture) {
	t.Helper()
	setting, err := f.repo.GetSettings(f.ctx())
	require.NoError(t, err)
	require.Nil(t, setting.DnsAutoSwitchEnabled)
	require.Nil(t, setting.EnabledAt)
	m405SetGate(t, f, true)
	first := f.now()
	row := f.repo.Nodes.client.MonitorSetting.GetX(f.ctx(), 1)
	require.NotNil(t, row.EnabledAt)
	require.True(t, first.Equal(*row.EnabledAt))
	f.line.dns.now = f.now().Add(time.Second)
	m405SetGate(t, f, true)
	row = f.repo.Nodes.client.MonitorSetting.GetX(f.ctx(), 1)
	require.True(t, first.Equal(*row.EnabledAt), "true to true does not reset evidence freshness")
	m405SetGate(t, f, false)
	row = f.repo.Nodes.client.MonitorSetting.GetX(f.ctx(), 1)
	require.NotNil(t, row.DNSAutoSwitchEnabled)
	require.False(t, *row.DNSAutoSwitchEnabled)
	var disabled *biz.TaskDeferred
	require.ErrorAs(t, f.repo.monitorEligible(f.ctx(), f.repo.Nodes.client, f.target(t), row), &disabled)
	require.Equal(t, "MONITOR_SWITCH_DISABLED", disabled.Reason)
	f.line.dns.now = f.now().Add(time.Second)
	m405SetGate(t, f, true)
	row = f.repo.Nodes.client.MonitorSetting.GetX(f.ctx(), 1)
	require.NotNil(t, row.EnabledAt)
	require.True(t, f.now().Equal(*row.EnabledAt), "false to true replaces the old enabled boundary")
	setting, err = f.repo.GetSettings(f.ctx())
	require.NoError(t, err)
	_, err = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}}})
	require.NoError(t, err)
	row = f.repo.Nodes.client.MonitorSetting.GetX(f.ctx(), 1)
	require.Nil(t, row.DNSAutoSwitchEnabled)
	require.Nil(t, row.EnabledAt)
}

func TestM405U063ReopenRequiresFreshRound(t *testing.T) {
	f := newM405(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	m405ReopenRequiresFreshRound(t, f)
}

// U-063: reopening still requires a new qualified judgement and current points/version, never old evidence.
func m405ReopenRequiresFreshRound(t *testing.T, f *m405Fixture) {
	t.Helper()
	m405SetGate(t, f, false)
	f.round(t, true)
	f.line.dns.now = f.now().Add(time.Second)
	m405SetGate(t, f, true)
	setting := f.repo.Nodes.client.MonitorSetting.GetX(f.ctx(), 1)
	var wait *biz.TaskDeferred
	require.ErrorAs(t, f.repo.monitorEligible(f.ctx(), f.repo.Nodes.client, f.target(t), setting), &wait)
	require.Equal(t, "MONITOR_EVIDENCE_WAIT", wait.Reason)
	f.next(t)
	f.round(t, true)
	require.NoError(t, f.repo.monitorEligible(f.ctx(), f.repo.Nodes.client, f.target(t), setting))
	point := f.points[0]
	require.NoError(t, f.repo.Nodes.client.MonitorPoint.UpdateOne(point).SetLastHeartbeatAt(f.now().Add(-61*time.Second)).Exec(f.ctx()))
	require.ErrorAs(t, f.repo.monitorEligible(f.ctx(), f.repo.Nodes.client, f.target(t), setting), &wait)
	_, err := f.repo.Heartbeat(f.ctx(), point.ID, &wire.HeartbeatRequest{MonitorVersion: "FAKE_M405_1.0", Capabilities: []string{"monitor-v1"}})
	require.NoError(t, err)
	changed := *f.target(t)
	changed.Revision++
	ready, err := f.repo.targetQuorumReady(f.ctx(), f.repo.Nodes.client, &changed)
	require.NoError(t, err)
	require.False(t, ready, "no older target version can supply a settled judgement")
}

func TestM405U063SettledEvidenceSurvivesOpenRound(t *testing.T) {
	f := newM405(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	m405SetGate(t, f, true)
	m405SettledEvidenceSurvivesOpenRound(t, f)
}

// U-063/R-MON-05/06: a new OPEN assignment must not hide the last current settled judgement.
// A newer settled insufficient round still blocks both claim and the actual provider preflight.
func m405SettledEvidenceSurvivesOpenRound(t *testing.T, f *m405Fixture) {
	t.Helper()
	c := f.repo.Nodes.client
	f.line.source.roots = []uint64{f.line.dns.root.Id}
	f.line.save(t, &pb.LineMemberInput{NodeId: f.line.nodes[0].ID, DnsLine: "DEFAULT"})
	m405Drain(t, f)
	require.Equal(t, 1, f.line.dns.provider.creates)
	f.next(t)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	m405Drain(t, f)
	require.True(t, f.target(t).AppliedPaused)
	require.Equal(t, 1, f.line.dns.provider.deletes)
	f.next(t)
	f.round(t, true)
	f.next(t)
	settled := f.round(t, true)
	require.False(t, f.target(t).AvailabilityPaused)
	require.True(t, f.target(t).Pending)
	f.next(t)
	open := f.assignment(t)
	require.Greater(t, open.RoundId, settled.RoundId)
	require.Nil(t, c.MonitorRound.GetX(f.ctx(), open.RoundId).SettledAt)
	require.Equal(t, open.RoundId, f.target(t).LastRoundID, "the newest assignment remains exposed to callers")
	ready, err := f.repo.targetQuorumReady(f.ctx(), c, f.target(t))
	require.NoError(t, err)
	require.True(t, ready, "a new open assignment does not erase the current settled healthy evidence")
	_, err = f.run(t, biz.MonitorConvergeTask)
	var wait *biz.TaskDeferred
	require.ErrorAs(t, err, &wait)
	require.Equal(t, "MONITOR_DNS_READBACK_WAIT", wait.Reason)
	dnsJob, err := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.DNSRecordTaskType})
	require.NoError(t, err)
	require.NotNil(t, dnsJob, "DNS claim uses the same settled evidence while the next round is open")
	dnsTask := c.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(dnsJob.ID)).OnlyX(f.ctx())
	require.NoError(t, f.repo.GuardDNS(f.ctx(), c, dnsTask))
	f.line.dns.now = open.Deadline.AsTime()
	require.NoError(t, f.repo.Sweep(f.ctx()))
	require.Equal(t, "INSUFFICIENT_POINTS", c.MonitorRound.GetX(f.ctx(), open.RoundId).Status)
	require.Nil(t, c.MonitorRound.Query().Where(monitorround.SettledAtIsNil()).OnlyX(f.ctx()).SettledAt)
	ready, err = f.repo.targetQuorumReady(f.ctx(), c, f.target(t))
	require.NoError(t, err)
	require.False(t, ready, "the newer settled insufficient judgement cannot fall back to older healthy evidence")
	require.ErrorAs(t, f.repo.GuardDNS(f.ctx(), c, dnsTask), &wait)
	err = f.line.dns.repo.Execute(f.ctx(), dnsJob)
	require.ErrorAs(t, err, &wait)
	require.Equal(t, "MONITOR_EVIDENCE_WAIT", wait.Reason)
	require.NoError(t, f.repo.System.FinishTask(f.ctx(), dnsJob, f.now(), err, ""))
	require.Equal(t, int32(0), c.Outbox.GetX(f.ctx(), dnsJob.ID).Attempts)
	f.line.dns.now = f.now().Add(6 * time.Second)
	job, err := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.DNSRecordTaskType})
	require.NoError(t, err)
	require.Nil(t, job)
	require.Equal(t, outbox.StatusRETRY, c.Outbox.GetX(f.ctx(), dnsJob.ID).Status)
	require.Equal(t, 1, f.line.dns.provider.creates)
	require.Equal(t, 1, f.line.dns.provider.deletes)
	f.next(t)
	f.round(t, true)
	m405Drain(t, f)
	target := f.target(t)
	require.False(t, target.AvailabilityPaused)
	require.False(t, target.AppliedPaused)
	require.False(t, target.Pending)
	require.Equal(t, "VERIFIED", target.DNSStatus)
	require.Equal(t, 2, f.line.dns.provider.creates)
	require.Equal(t, 1, f.line.dns.provider.deletes)
}
