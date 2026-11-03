package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/notificationtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
	"time"
)

// R-MON-03/06: NONE still produces one durable threshold notice, without a DNS intent.
func TestM405NotificationsIndependentOfDNSActionAndReliableRetry(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	require.NoError(t, f.repo.System.Initialize(f.ctx()))
	admin, e := c.User.Create().SetUsername("FAKE_M405_ADMIN").SetUserType("ADMIN").SetTenantID(0).SetStatus(user.StatusNormal).SetEmail("fake-m405@example.invalid").Save(f.ctx())
	require.NoError(t, e)
	customer, e := c.User.Create().SetUsername("FAKE_M405_CUSTOMER").SetUserType("CUSTOMER").SetTenantID(0).SetStatus(user.StatusNormal).Save(f.ctx())
	require.NoError(t, e)
	rule := &pb.MonitorNotificationRule{Event: "FAILED", Email: true, AdminIds: []uint64{uint64(admin.ID)}, Subject: "FAKE M405 failure", Content: "FAKE M405 controlled notice"}
	require.Error(t, f.repo.validateNotifications(f.ctx(), c, []*pb.MonitorNotificationRule{{Event: "FAILED", Email: true, AdminIds: []uint64{uint64(customer.ID)}, Subject: "FAKE", Content: "FAKE"}}), "customer IDs cannot become administrative notification recipients")
	require.Error(t, f.repo.validateNotifications(f.ctx(), c, []*pb.MonitorNotificationRule{{Event: "UNKNOWN"}}))
	setting, e := f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{Notifications: []*pb.MonitorNotificationRule{rule, {Event: "RECOVERED", Email: true, AdminIds: rule.AdminIds, Subject: "FAKE M405 recovered", Content: rule.Content}}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"notifications"}}})
	require.NoError(t, e)
	mail, e := f.repo.System.GetMail(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.System.UpdateMail(f.ctx(), &pb.UpdateMailSettingRequest{Revision: mail.Revision, Data: &pb.MailSetting{Host: trans.Ptr("127.0.0.1"), Port: trans.Ptr(uint32(2525)), From: trans.Ptr("fake-m405@example.invalid"), TlsMode: trans.Ptr("NONE")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"host", "port", "from", "tls_mode"}}})
	require.NoError(t, e)
	p, e := f.repo.GetPolicy(f.ctx(), f.policy.Id)
	require.NoError(t, e)
	_, e = f.repo.UpdatePolicy(f.ctx(), &pb.UpdateMonitorPolicyRequest{Id: p.Id, Revision: p.Revision, Data: &pb.MonitorPolicy{Action: trans.Ptr("NONE")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"action"}}})
	require.NoError(t, e)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	require.False(t, f.target(t).AvailabilityPaused)
	require.False(t, f.target(t).Pending)
	require.Equal(t, 1, c.MonitorSwitchLog.Query().Where(monitorswitchlog.EventEQ("FAILED")).CountX(f.ctx()))
	require.Equal(t, 1, c.NotificationTask.Query().CountX(f.ctx()))
	require.Zero(t, c.Outbox.Query().Where(outbox.TypeEQ(biz.MonitorConvergeTask)).CountX(f.ctx()))
	require.Zero(t, c.Outbox.Query().Where(outbox.TypeEQ(biz.DNSRecordTaskType)).CountX(f.ctx()))
	attempts := 0
	f.repo.DeliverNotice = func(_ context.Context, n MonitorNoticePayload) error {
		attempts++
		require.Equal(t, "FAILED", n.Event)
		require.Equal(t, uint64(admin.ID), n.AdminID)
		if attempts == 1 {
			return errors.New("FAKE_M405_TEMPORARY_DELIVERY_FAILURE")
		}
		return nil
	}
	job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorNoticeTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	e = f.repo.ExecuteNotice(f.ctx(), job)
	require.Error(t, e)
	require.NoError(t, f.repo.System.FinishTask(f.ctx(), job, f.now(), e, ""))
	require.Equal(t, outbox.StatusRETRY, c.Outbox.GetX(f.ctx(), job.ID).Status)
	f.line.dns.now = f.now().Add(time.Minute)
	retry, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorNoticeTask})
	require.NoError(t, e)
	require.Equal(t, job.ID, retry.ID)
	require.NoError(t, f.repo.ExecuteNotice(f.ctx(), retry))
	require.NoError(t, f.repo.System.FinishTask(f.ctx(), retry, f.now(), nil, ""))
	require.Equal(t, 2, attempts)
	f.next(t)
	f.round(t, true)
	f.next(t)
	f.round(t, true)
	require.Equal(t, 1, c.MonitorSwitchLog.Query().Where(monitorswitchlog.EventEQ("RECOVERED")).CountX(f.ctx()))
	require.Equal(t, 2, c.NotificationTask.Query().Where(notificationtask.MessageTypeIn("MONITOR_FAILED", "MONITOR_RECOVERED")).CountX(f.ctx()))
	job, e = f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorNoticeTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	setting, e = f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"notifications"}}})
	require.NoError(t, e)
	var cancelled *biz.TaskCancellation
	require.ErrorAs(t, f.repo.ExecuteNotice(f.ctx(), job), &cancelled)
	require.Equal(t, "MONITOR_NOTIFICATION_REVOKED", cancelled.Reason)
	require.Equal(t, 2, attempts)
	require.Zero(t, f.line.dns.provider.creates)
	require.Zero(t, f.line.dns.provider.deletes)
}
