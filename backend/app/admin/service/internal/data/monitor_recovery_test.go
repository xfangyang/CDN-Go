package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
	"time"
)

func m405SetGate(t *testing.T, f *m405Fixture, value bool) {
	t.Helper()
	s, e := f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: s.Revision, Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: &value}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}}})
	require.NoError(t, e)
}
func m405Drain(t *testing.T, f *m405Fixture) {
	t.Helper()
	for range 12 {
		worked := false
		for _, kind := range []string{biz.MonitorConvergeTask, biz.DNSRecordTaskType} {
			for range 20 {
				job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{kind})
				require.NoError(t, e)
				if job == nil {
					break
				}
				worked = true
				var err error
				if kind == biz.MonitorConvergeTask {
					err = f.repo.ExecuteConvergence(f.ctx(), job)
				} else {
					err = f.line.dns.repo.Execute(f.ctx(), job)
				}
				reason := ""
				var cancelled *biz.TaskCancellation
				var wait *biz.TaskDeferred
				if errors.As(err, &cancelled) {
					reason = cancelled.Reason
				} else if !errors.As(err, &wait) {
					require.NoError(t, err)
				}
				require.NoError(t, f.repo.System.FinishTask(f.ctx(), job, f.now(), err, reason))
			}
		}
		if !worked {
			return
		}
		f.line.dns.now = f.now().Add(5 * time.Second)
	}
	t.Fatal("monitor fixture failed to drain bounded task graph")
}

// R-MON-05/06/U-063: ordinary member writes use applied monitor routing, including while the gate is off.
func TestM405AppliedPauseSurvivesMemberSaveAndWeightChange(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	account, e := f.line.dns.repo.CreateAccount(f.ctx(), &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE M405 weighted native"), Provider: trans.Ptr("huaweicloud"), CredentialsJson: trans.Ptr(`{"credentials":{"access_key":"FAKE_M405_ACCESS","secret_key":"FAKE_M405_SECRET"}}`), Ttl: trans.Ptr(uint32(600))}})
	require.NoError(t, e)
	root, e := f.line.dns.repo.CreateRoot(f.ctx(), &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("weighted.example.test"), DnsAccountId: &account.Id}})
	require.NoError(t, e)
	f.line.source.roots = []uint64{root.Id}
	main := &pb.LineMemberInput{NodeId: f.line.nodes[0].ID, DnsLine: "DEFAULT"}
	additional := &pb.LineMemberInput{NodeId: f.line.nodes[0].ID, NodeIpId: f.line.ip.ID, DnsLine: "DEFAULT"}
	f.line.save(t, main, additional)
	m405Drain(t, f)
	require.Len(t, f.line.dns.provider.rows, 2)
	m405SetGate(t, f, true)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	m405Drain(t, f)
	require.True(t, f.target(t).AppliedPaused)
	require.False(t, f.target(t).Pending)
	require.Len(t, f.line.dns.provider.rows, 1)
	for _, native := range f.line.dns.provider.rows {
		require.Equal(t, []string{f.line.ip.IP}, native.Values)
	}
	beforeCreates, beforeDeletes := f.line.dns.provider.creates, f.line.dns.provider.deletes
	m405SetGate(t, f, false)
	f.line.save(t, main, additional)
	main.Weight = trans.Ptr(uint32(2))
	f.line.save(t, main, additional)
	m405Drain(t, f)
	require.Equal(t, beforeCreates, f.line.dns.provider.creates)
	require.Equal(t, beforeDeletes, f.line.dns.provider.deletes)
	require.True(t, f.target(t).AppliedPaused)
	require.False(t, f.target(t).Pending)
	for _, native := range f.line.dns.provider.rows {
		require.Equal(t, []string{f.line.ip.IP}, native.Values)
	}
}

// U-063/U-057: withdrawing the last policy during unknown DELETE preserves the fact and queues guarded restoration.
func TestM405WithdrawnPolicyAfterUnknownDeleteEventuallyRestores(t *testing.T) {
	runM405WithdrawnPolicy(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405WithdrawnPolicy(t *testing.T, c *ent.Client, driver string) {
	runM405WithdrawnPolicyCase(t, c, driver, false)
}
func TestM405WithdrawnPolicyRetiresWithoutNewDNSGeneration(t *testing.T) {
	runM405WithdrawnPolicyCase(t, enttest.NewEntClientForTest(t).Client(), "sqlite3", true)
}
func runM405WithdrawnPolicyCase(t *testing.T, c *ent.Client, driver string, removeMembers bool) {
	f := newM405(t, c, driver)
	f.line.source.roots = []uint64{f.line.dns.root.Id}
	f.line.save(t, &pb.LineMemberInput{NodeId: f.line.nodes[0].ID, DnsLine: "DEFAULT"})
	m405Drain(t, f)
	require.Equal(t, 1, f.line.dns.provider.creates)
	m405SetGate(t, f, true)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	oldConvergence, e := f.run(t, biz.MonitorConvergeTask)
	var wait *biz.TaskDeferred
	require.ErrorAs(t, e, &wait)
	f.line.dns.provider.loseDelete = true
	_, e = f.run(t, biz.DNSRecordTaskType)
	require.Error(t, e)
	require.Empty(t, f.line.dns.provider.rows)
	require.False(t, f.target(t).AppliedPaused)
	state := c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyHasPrefix(fmt.Sprintf("line:%d:", f.line.group.Id))).OnlyX(f.ctx())
	oldDelete := c.DNSRecordTask.Query().Where(dnsrecordtask.StateIDEQ(state.ID), dnsrecordtask.OperationEQ(dnsrecordtask.OperationDELETE)).OnlyX(f.ctx())
	require.NotZero(t, state.IntentGeneration)
	p, e := f.repo.GetPolicy(f.ctx(), f.policy.Id)
	require.NoError(t, e)
	require.NoError(t, f.repo.DeletePolicy(f.ctx(), p.Id, p.Revision))
	require.True(t, f.target(t).Withdrawn)
	require.False(t, f.target(t).Pending)
	m405SetGate(t, f, false)
	f.line.dns.now = f.now().Add(time.Minute)
	_, e = f.run(t, biz.DNSRecordTaskType)
	require.NoError(t, e)
	require.Equal(t, 1, f.line.dns.provider.deletes, "unknown DELETE is recovered only by reading its exact ID")
	require.True(t, f.target(t).AppliedPaused)
	require.True(t, f.target(t).Pending)
	logs := c.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(f.targetID), monitorswitchlog.EventEQ("CONFIGURATION_WITHDRAWN")).AllX(f.ctx())
	require.Len(t, logs, 1)
	require.NotNil(t, logs[0].OutboxID)
	for range 2 {
		require.NoError(t, f.repo.Nodes.transaction(f.ctx(), func(ctx context.Context, tx *ent.Tx) error { return f.repo.ConfirmDNSReadback(ctx, tx, oldDelete) }))
	}
	require.Equal(t, 1, c.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(f.targetID), monitorswitchlog.EventEQ("CONFIGURATION_WITHDRAWN")).CountX(f.ctx()), "same old receipt has one current successor")
	m405Drain(t, f)
	require.True(t, f.target(t).AppliedPaused)
	require.True(t, f.target(t).Pending)
	require.Zero(t, c.Outbox.GetX(f.ctx(), *logs[0].OutboxID).Attempts, "gate-off compensation waits without another attempt")
	if removeMembers {
		f.line.save(t)
	}
	m405SetGate(t, f, true)
	f.line.dns.now = f.now().Add(5 * time.Second)
	m405Drain(t, f)
	require.False(t, f.target(t).AppliedPaused)
	require.False(t, f.target(t).Pending)
	require.True(t, f.target(t).Withdrawn)
	expectedCreates := 2
	if removeMembers {
		expectedCreates = 1
		require.Empty(t, f.line.dns.provider.rows)
		require.Equal(t, state.DesiredGeneration, c.DNSRecordState.GetX(f.ctx(), state.ID).DesiredGeneration, "no membership convergence need not create another DNS generation")
	} else {
		require.Len(t, f.line.dns.provider.rows, 1)
	}
	require.Equal(t, expectedCreates, f.line.dns.provider.creates)
	require.Equal(t, 1, f.line.dns.provider.deletes)
	for _, native := range f.line.dns.provider.rows {
		require.Equal(t, []string{f.line.nodes[0].MainIP}, native.Values)
	}
	require.Equal(t, outbox.StatusSUCCEEDED, c.Outbox.GetX(f.ctx(), *logs[0].OutboxID).Status)
	logCount, taskCount := c.MonitorSwitchLog.Query().CountX(f.ctx()), c.Outbox.Query().CountX(f.ctx())
	for range 2 {
		require.NoError(t, f.repo.Nodes.transaction(f.ctx(), func(ctx context.Context, tx *ent.Tx) error { return f.repo.ConfirmDNSReadback(ctx, tx, oldDelete) }))
	}
	require.Error(t, f.repo.ExecuteConvergence(f.ctx(), oldConvergence), "terminal old switch work cannot execute again")
	require.False(t, f.target(t).AppliedPaused)
	require.False(t, f.target(t).Pending)
	require.Equal(t, logCount, c.MonitorSwitchLog.Query().CountX(f.ctx()))
	require.Equal(t, taskCount, c.Outbox.Query().CountX(f.ctx()))
	require.Equal(t, expectedCreates, f.line.dns.provider.creates)
	require.Equal(t, 1, f.line.dns.provider.deletes)
}
