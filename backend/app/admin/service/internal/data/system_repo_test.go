package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	msg "cdn-go/api/gen/go/internal_message/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnmessage"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/notificationtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
	"testing"
	"time"
)

func m204CreateCustomer(t *testing.T, r *CustomerRepo, name string, verified bool) *pb.Customer {
	t.Helper()
	ctx := appViewer.NewSystemViewerContext(context.Background())
	customer, err := r.CreateCustomer(ctx, &pb.CreateCustomerRequest{Data: &pb.Customer{Username: trans.Ptr(name), Email: trans.Ptr(name + "@example.invalid")}, Password: m202Encrypted(t, m202Password)})
	require.NoError(t, err)
	if verified {
		require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", customer.GetEmail(), uint32(customer.UserId)))
		code := m202Code(t, r, customer.GetEmail(), "BIND_EMAIL")
		require.NoError(t, r.BindEmail(ctx, "cdn-user", uint32(customer.UserId), customer.GetEmail(), code, m202Encrypted(t, m202Password)))
	}
	return customer
}
func m204Subscribe(t *testing.T, r *SystemRepo, uid uint64, enabled bool) {
	t.Helper()
	ctx := context.Background()
	list, err := r.ListSubscriptions(ctx, uid)
	require.NoError(t, err)
	var selected *pb.CdnNotificationSubscription
	for _, row := range list.Items {
		if row.MessageType == pb.MessageType_MESSAGE_TYPE_PACKAGE_EXPIRY {
			selected = row
		}
	}
	require.NotNil(t, selected)
	_, err = r.UpdateSubscription(ctx, uid, &pb.UpdateNotificationSubscriptionRequest{MessageType: pb.MessageType_MESSAGE_TYPE_PACKAGE_EXPIRY, Data: &pb.CdnNotificationSubscription{EmailEnabled: enabled}, Revision: selected.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"email_enabled"}}})
	require.NoError(t, err)
}
func m204Event(uid uint64, key string) biz.NotificationSnapshot {
	return biz.NotificationSnapshot{UserID: uid, EventKey: key, MessageType: "PACKAGE_EXPIRY", Channel: "EMAIL", Title: "Test-only notification", Content: "Test-only private body"}
}
func TestM204SystemSettingsAnnouncementsAndOwnedMessages(t *testing.T) {
	runM204SystemData(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM204SystemData(t *testing.T, client *ent.Client, driver string) {
	t.Helper()
	customers := m202Repository(t, client, driver)
	r := NewSystemRepo(customers)
	ctx := appViewer.NewSystemViewerContext(context.Background())
	a := m204CreateCustomer(t, customers, "test-only-m204-a", true)
	b := m204CreateCustomer(t, customers, "test-only-m204-b", false)
	for _, section := range biz.SystemSections {
		cfg, err := r.GetSection(ctx, section)
		require.NoError(t, err)
		require.Equal(t, section, cfg.Section)
		require.NotZero(t, cfg.Revision)
	}
	site, err := r.GetSection(ctx, "site")
	require.NoError(t, err)
	data, _ := structpb.NewStruct(map[string]any{"name": "Test-only site"})
	request := &pb.UpdateSystemSettingRequest{Section: "site", Data: &pb.SystemSetting{Values: data}, Revision: site.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}
	updated, err := r.UpdateSection(ctx, request)
	require.NoError(t, err)
	require.Equal(t, "Test-only site", updated.Values.AsMap()["name"])
	_, err = r.UpdateSection(ctx, request)
	require.Error(t, err)
	retain, err := r.GetSection(ctx, "retention")
	require.NoError(t, err)
	require.Empty(t, retain.Values.AsMap(), "U-024 no invented deletion defaults")
	retainValues, _ := structpb.NewStruct(map[string]any{"accessLogDays": float64(30)})
	retain, err = r.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{Section: "retention", Data: &pb.SystemSetting{Values: retainValues}, Revision: retain.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"access_log_days"}}})
	require.NoError(t, err)
	require.Equal(t, float64(30), retain.Values.AsMap()["accessLogDays"], "R-MSG-01 Struct JSON keys and decoded FieldMask must agree")
	sms, err := r.GetSection(ctx, "sms")
	require.NoError(t, err)
	values, _ := structpb.NewStruct(map[string]any{"provider": "test-only-unavailable"})
	secret := "test-only-sms-credential-abcd"
	sms, err = r.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{Section: "sms", Data: &pb.SystemSetting{Values: values}, Revision: sms.Revision, Secret: &secret, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"provider", "secret"}}})
	require.NoError(t, err)
	require.True(t, sms.HasSecret)
	require.Equal(t, "abcd", sms.SecretLastFour)
	require.NotContains(t, fmt.Sprint(sms.Values.AsMap()), secret)
	bad, _ := structpb.NewStruct(map[string]any{"credential": secret})
	_, err = r.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{Section: "sms", Data: &pb.SystemSetting{Values: bad}, Revision: sms.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"credential"}}})
	require.Error(t, err)
	visible, err := r.CreateAnnouncement(ctx, &pb.CreateAnnouncementRequest{Data: &pb.CdnAnnouncement{Title: trans.Ptr("Test-only visible"), Content: trans.Ptr("<p>Test-only content</p>"), Visible: trans.Ptr(true)}})
	require.NoError(t, err)
	hidden, err := r.CreateAnnouncement(ctx, &pb.CreateAnnouncementRequest{Data: &pb.CdnAnnouncement{Title: trans.Ptr("Test-only hidden"), Content: trans.Ptr("<p>Hidden</p>")}})
	require.NoError(t, err)
	list, err := r.ListAnnouncements(ctx, &paging.PagingRequest{}, true)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, visible.Id, list.Items[0].Id)
	require.Equal(t, "INFO", list.Items[0].GetStyle())
	_, err = r.GetAnnouncement(ctx, hidden.Id, true)
	require.Error(t, err)
	_, err = r.ListAnnouncements(ctx, &paging.PagingRequest{NoPaging: trans.Ptr(true)}, true)
	require.Error(t, err)
	_, err = r.UpdateAnnouncement(ctx, &pb.UpdateAnnouncementRequest{Id: visible.Id, Revision: visible.Revision, Data: &pb.CdnAnnouncement{Visible: trans.Ptr(false)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"visible"}}})
	require.NoError(t, err)
	_, err = r.GetAnnouncement(ctx, visible.Id, true)
	require.Error(t, err)
	_, err = r.UpdateAnnouncement(ctx, &pb.UpdateAnnouncementRequest{Id: visible.Id, Revision: visible.Revision, Data: &pb.CdnAnnouncement{Visible: trans.Ptr(true)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"visible"}}})
	require.Error(t, err)
	require.NoError(t, r.PersistInternalCustomerCopy(ctx, uint32(a.UserId), 99, "Test-only message A", "Test-only A body"))
	require.NoError(t, r.PersistInternalCustomerCopy(ctx, uint32(a.UserId), 99, "Test-only duplicate", "Test-only body"))
	require.NoError(t, r.PersistInternalCustomerCopy(ctx, uint32(b.UserId), 99, "Test-only message B", "Test-only B body"))
	messages, err := r.ListCustomerMessages(ctx, &paging.PagingRequest{}, a.UserId)
	require.NoError(t, err)
	require.Len(t, messages.Items, 1)
	ownedID := messages.Items[0].Id
	_, err = r.GetCustomerMessage(ctx, ownedID, b.UserId)
	require.Error(t, err)
	_, err = r.MarkCustomerMessageRead(ctx, ownedID, b.UserId)
	require.Error(t, err)
	_, err = r.ListCustomerMessages(ctx, &paging.PagingRequest{NoPaging: trans.Ptr(true)}, a.UserId)
	require.Error(t, err)
	_, err = r.ListCustomerMessages(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"userId":"1"}`}}, a.UserId)
	require.Error(t, err)
	read, err := r.MarkCustomerMessageRead(ctx, ownedID, a.UserId)
	require.NoError(t, err)
	require.NotNil(t, read.ReadAt)
	again, err := r.MarkCustomerMessageRead(ctx, ownedID, a.UserId)
	require.NoError(t, err)
	require.Equal(t, read.ReadAt.AsTime(), again.ReadAt.AsTime())
	require.NoError(t, r.MarkAllCustomerMessagesRead(ctx, a.UserId))
	other, err := r.ListCustomerMessages(ctx, &paging.PagingRequest{}, b.UserId)
	require.NoError(t, err)
	require.Nil(t, other.Items[0].ReadAt)
	before, err := client.InternalMessage.Query().Count(ctx)
	require.NoError(t, err)
	fail := true
	client.Outbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpCreate) {
				return nil, errors.New("test-only-outbox-insert-failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	_, err = r.QueueInternalMessage(ctx, &msg.SendMessageRequest{Title: trans.Ptr("Test-only atomic"), Content: "Test-only body", RecipientUserId: trans.Ptr(uint32(a.UserId))}, uint32(b.UserId))
	require.Error(t, err)
	after, err := client.InternalMessage.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)
	fail = false
	_, err = r.QueueInternalMessage(ctx, &msg.SendMessageRequest{Title: trans.Ptr("Test-only atomic"), Content: "Test-only body", RecipientUserId: trans.Ptr(uint32(a.UserId))}, uint32(b.UserId))
	require.NoError(t, err)
	count, err := client.CDNMessage.Query().Where(cdnmessage.UserIDEQ(a.UserId)).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count, "recipient copy is only delivered by task")
}
func TestM204NotificationConsentAndRetries_U028(t *testing.T) {
	runM204NotificationConsent(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM204NotificationConsent(t *testing.T, client *ent.Client, driver string) {
	t.Helper()
	customers := m202Repository(t, client, driver)
	r := NewSystemRepo(customers)
	ctx := appViewer.NewSystemViewerContext(context.Background())
	a := m204CreateCustomer(t, customers, "test-only-m204-verified", true)
	b := m204CreateCustomer(t, customers, "test-only-m204-unverified", false)
	prefs, err := r.ListSubscriptions(ctx, a.UserId)
	require.NoError(t, err)
	require.Len(t, prefs.Items, 6)
	for _, pref := range prefs.Items {
		require.False(t, pref.EmailEnabled)
		require.False(t, pref.SmsEnabled)
	}
	result, err := r.QueueNotification(ctx, m204Event(a.UserId, "test-only-off"))
	require.NoError(t, err)
	require.False(t, result.Queued)
	require.Equal(t, "UNSUBSCRIBED", result.Reason)
	m204Subscribe(t, r, b.UserId, true)
	prefs, err = r.ListSubscriptions(ctx, b.UserId)
	require.NoError(t, err)
	require.True(t, prefs.Items[0].EmailEnabled)
	require.False(t, prefs.Items[0].EmailDeliverable)
	require.Equal(t, "CONTACT_UNVERIFIED", prefs.Items[0].EmailReason)
	result, err = r.QueueNotification(ctx, m204Event(b.UserId, "test-only-unverified"))
	require.NoError(t, err)
	require.False(t, result.Queued)
	require.Equal(t, "CONTACT_UNVERIFIED", result.Reason)
	m204Subscribe(t, r, a.UserId, true)
	queued, err := r.QueueNotification(ctx, m204Event(a.UserId, "test-only-retry"))
	require.NoError(t, err)
	require.True(t, queued.Queued)
	duplicate, err := r.QueueNotification(ctx, m204Event(a.UserId, "test-only-retry"))
	require.NoError(t, err)
	require.Equal(t, queued.TaskID, duplicate.TaskID)
	job, err := r.ClaimSystemNotification(ctx, r.Now())
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, a.GetEmail(), job.Payload.Notification.Target)
	reason, err := r.RecheckSystemNotification(ctx, job)
	require.NoError(t, err)
	require.Empty(t, reason)
	require.NoError(t, r.FinishSystemNotification(ctx, job, r.Now(), errors.New("test-only-smtp-failure"), ""))
	state, err := r.GetNotificationTask(ctx, queued.TaskID)
	require.NoError(t, err)
	require.Equal(t, "RETRY", state.Status)
	require.Equal(t, r.Now().Add(time.Minute), state.NextAttemptAt.AsTime())
	require.Equal(t, int32(1), state.Attempts)
	retry, err := r.ClaimSystemNotification(ctx, r.Now().Add(time.Minute-time.Nanosecond))
	require.NoError(t, err)
	require.Nil(t, retry)
	m204Subscribe(t, r, a.UserId, false)
	m204Subscribe(t, r, a.UserId, true)
	retry, err = r.ClaimSystemNotification(ctx, r.Now().Add(time.Minute))
	require.NoError(t, err)
	require.Nil(t, retry)
	state, err = r.GetNotificationTask(ctx, queued.TaskID)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", state.Status)
	require.Equal(t, "SUBSCRIPTION_REVOKED", state.LastError)
	queued, err = r.QueueNotification(ctx, m204Event(a.UserId, "test-only-claimed-then-opt-out"))
	require.NoError(t, err)
	job, err = r.ClaimSystemNotification(ctx, r.Now())
	require.NoError(t, err)
	require.NotNil(t, job)
	m204Subscribe(t, r, a.UserId, false)
	reason, err = r.RecheckSystemNotification(ctx, job)
	require.NoError(t, err)
	require.Equal(t, "SUBSCRIPTION_REVOKED", reason)
	require.NoError(t, r.FinishSystemNotification(ctx, job, r.Now(), nil, reason))
	m204Subscribe(t, r, a.UserId, true)
	queued, err = r.QueueNotification(ctx, m204Event(a.UserId, "test-only-rebind"))
	require.NoError(t, err)
	current, err := r.GetCustomer(ctx, a.Id)
	require.NoError(t, err)
	_, err = r.UpdateCustomer(ctx, &pb.UpdateCustomerRequest{Id: a.Id, Revision: current.Revision, Data: &pb.Customer{Email: trans.Ptr("test-only-rebound@example.invalid")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"email"}}})
	require.NoError(t, err)
	job, err = r.ClaimSystemNotification(ctx, r.Now())
	require.NoError(t, err)
	require.Nil(t, job)
	state, err = r.GetNotificationTask(ctx, queued.TaskID)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", state.Status)
	require.Equal(t, "CONTACT_UNVERIFIED", state.LastError)
	// Restore a verified current contact through the real U-026 binding transaction.
	clock := r.Now().Add(time.Minute)
	r.Now = func() time.Time { return clock }
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", "test-only-rebound@example.invalid", uint32(a.UserId)))
	code := m202Code(t, customers, "test-only-rebound@example.invalid", "BIND_EMAIL")
	require.NoError(t, r.BindEmail(ctx, "cdn-user", uint32(a.UserId), "test-only-rebound@example.invalid", code, m202Encrypted(t, m202Password)))
	fail := true
	client.NotificationTask.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpCreate) {
				return nil, errors.New("test-only-notification-task-failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	outboxBefore, err := client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := tx.Announcement.Create().SetTitle("Test-only rollback").SetContent("Test-only").Exec(ctx); e != nil {
			return e
		}
		_, e := r.RecordNotificationTx(ctx, tx, m204Event(a.UserId, "test-only-rollback"))
		return e
	})
	require.Error(t, err)
	outboxAfter, err := client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, outboxBefore, outboxAfter)
	count, err := client.Announcement.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	fail = false
	queued, err = r.QueueNotification(ctx, m204Event(a.UserId, "test-only-rollback"))
	require.NoError(t, err)
	require.True(t, queued.Queued)
	job, err = r.ClaimSystemNotification(ctx, r.Now())
	require.NoError(t, err)
	require.NotNil(t, job)
	oldJob := *job
	nextJob, err := r.ClaimSystemNotification(ctx, r.Now().Add(time.Minute))
	require.NoError(t, err)
	require.NotNil(t, nextJob)
	require.Equal(t, job.ID, nextJob.ID)
	require.Error(t, r.FinishSystemNotification(ctx, &oldJob, r.Now(), nil, ""), "expired worker cannot overwrite a newer lease")
	require.NoError(t, r.FinishSystemNotification(ctx, nextJob, r.Now(), nil, ""))
	terminal, err := r.GetNotificationTask(ctx, queued.TaskID)
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", terminal.Status)
	listed, err := r.ListNotificationTasks(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"status":"CANCELLED"}`}})
	require.NoError(t, err)
	require.NotEmpty(t, listed.Items)
	for _, row := range listed.Items {
		require.Equal(t, "CANCELLED", row.Status)
	}
	rows, err := client.Outbox.Query().Where(outbox.TypeEQ("CDN_NOTIFICATION")).All(ctx)
	require.NoError(t, err)
	for _, row := range rows {
		require.NotContains(t, row.PayloadCiphertext, "Test-only private body")
		require.NotContains(t, row.PayloadCiphertext, "@example.invalid")
	}
	// No previous skipped event is enqueued merely because contact conditions became valid.
	skipped, err := client.NotificationTask.Query().Where(notificationtask.EventKeyIn("test-only-off", "test-only-unverified")).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, skipped)
	profile, err := client.CustomerProfile.Query().Where(customerprofile.UserIDEQ(a.UserId)).Only(ctx)
	require.NoError(t, err)
	require.NotNil(t, profile.EmailVerifiedAt)
	// A missing configured channel does not prevent saving consent, and never queues a historical event.
	mail, err := r.GetMail(ctx)
	require.NoError(t, err)
	mail, err = r.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Data: &pb.MailSetting{Username: trans.Ptr("test-only-without-password")}, Revision: mail.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"username"}}})
	require.NoError(t, err)
	require.False(t, mail.Configured)
	prefs, err = r.ListSubscriptions(ctx, a.UserId)
	require.NoError(t, err)
	require.True(t, prefs.Items[0].EmailEnabled)
	require.False(t, prefs.Items[0].EmailDeliverable)
	require.Equal(t, "CHANNEL_UNAVAILABLE", prefs.Items[0].EmailReason)
	unavailable, err := r.QueueNotification(ctx, m204Event(a.UserId, "test-only-no-channel"))
	require.NoError(t, err)
	require.False(t, unavailable.Queued)
	require.Equal(t, "CHANNEL_UNAVAILABLE", unavailable.Reason)
	_, err = r.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Data: &pb.MailSetting{Username: trans.Ptr("")}, Revision: mail.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"username"}}})
	require.NoError(t, err)
	historical, err := client.NotificationTask.Query().Where(notificationtask.EventKeyEQ("test-only-no-channel")).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, historical)
	// A real failed attempt must recheck a subsequent verified rebinding before retry.
	queued, err = r.QueueNotification(ctx, m204Event(a.UserId, "test-only-retry-after-binding"))
	require.NoError(t, err)
	job, err = r.ClaimSystemNotification(ctx, r.Now())
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, r.FinishSystemNotification(ctx, job, r.Now(), errors.New("test-only-transient-smtp"), ""))
	clock = clock.Add(time.Minute)
	nextEmail := "test-only-final-contact@example.invalid"
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", nextEmail, uint32(a.UserId)))
	nextCode := m202Code(t, customers, nextEmail, "BIND_EMAIL")
	require.NoError(t, r.BindEmail(ctx, "cdn-user", uint32(a.UserId), nextEmail, nextCode, m202Encrypted(t, m202Password)))
	job, err = r.ClaimSystemNotification(ctx, r.Now())
	require.NoError(t, err)
	require.Nil(t, job)
	state, err = r.GetNotificationTask(ctx, queued.TaskID)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", state.Status)
	require.Equal(t, "CONTACT_CHANGED", state.LastError)
}
