package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
	"time"
)

// §6.4: lease recovery, backoff, redaction and terminal states survive worker restarts.
func TestM202MailOutboxRetryLeaseAndDeadline(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := context.Background()
	now := r.Now()
	require.NoError(t, r.TestMail(ctx, "test-only-retry@example.invalid"))
	job, err := r.ClaimMail(ctx, now)
	require.NoError(t, err)
	require.NotNil(t, job)
	got, err := r.ClaimMail(ctx, now.Add(time.Minute-time.Nanosecond))
	require.NoError(t, err)
	require.Nil(t, got)
	reclaimed, err := r.ClaimMail(ctx, now.Add(time.Minute))
	require.NoError(t, err)
	require.NotNil(t, reclaimed)
	require.Error(t, r.FinishMail(ctx, job, now.Add(time.Minute), nil), "expired worker cannot finish a reclaimed row")
	require.NoError(t, r.FinishMail(ctx, reclaimed, now.Add(time.Minute), errors.New("test-only SMTP reply must not be persisted")))
	row, err := r.client.Outbox.Get(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, outbox.StatusRETRY, row.Status)
	require.Equal(t, "SMTP_DELIVERY_FAILED", row.LastError)
	require.Equal(t, now.Add(6*time.Minute), row.NextAttemptAt)
	got, err = r.ClaimMail(ctx, row.NextAttemptAt.Add(-time.Nanosecond))
	require.NoError(t, err)
	require.Nil(t, got)
	got, err = r.ClaimMail(ctx, row.NextAttemptAt)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.NoError(t, r.FinishMail(ctx, got, row.NextAttemptAt, nil))
	row, err = r.client.Outbox.Get(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, outbox.StatusSUCCEEDED, row.Status)
	require.NotNil(t, row.CompletedAt)
	content, err := r.secrets.Open("master:mail-outbox:"+row.EventKey, row.PayloadCiphertext)
	require.NoError(t, err)
	require.True(t, string(content) == "{}")
	clear(content)
	require.Error(t, r.FinishMail(ctx, got, now, nil))
	require.Error(t, r.FinishMail(ctx, nil, now, nil))
	require.NoError(t, r.TestMail(ctx, "test-only-deadline@example.invalid"))
	job, err = r.ClaimMail(ctx, now)
	require.NoError(t, err)
	require.NoError(t, r.FinishMail(ctx, job, now, errors.New("test-only unavailable")))
	got, err = r.ClaimMail(ctx, now.Add(24*time.Hour))
	require.NoError(t, err)
	require.Nil(t, got)
	row, err = r.client.Outbox.Get(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, outbox.StatusFAILED, row.Status)
	require.Equal(t, "MAIL_RETRY_DEADLINE", row.LastError)
}

// U-026: superseded and exactly expired code emails are never sent.
func TestM202MailOutboxRejectsOldAndExpiredCodes_U026(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := context.Background()
	m202Enable(t, r)
	now := r.Now()
	r.Now = func() time.Time { return now }
	email := "test-only-stale-mail@example.invalid"
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
	now = now.Add(time.Minute)
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
	job, err := r.ClaimMail(ctx, now)
	require.NoError(t, err)
	require.NotNil(t, job)
	rows, err := r.client.Outbox.Query().Order(outbox.ByID()).All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, outbox.StatusCANCELLED, rows[0].Status)
	require.Equal(t, "VERIFICATION_STALE", rows[0].LastError)
	_, err = r.ClaimMail(ctx, now.Add(10*time.Minute))
	require.NoError(t, err)
	row, err := r.client.Outbox.Get(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, outbox.StatusCANCELLED, row.Status)
	require.Equal(t, "VERIFICATION_EXPIRED", row.LastError)
}

// §8.1: secrets have one encrypted source, revision conflicts never overwrite it.
func TestM202SMTPSettingsRevisionAndManagedChannel(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := context.Background()
	before, err := r.GetMail(ctx)
	require.NoError(t, err)
	fake := "Test-only-SMTP-password-0042"
	updated, err := r.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Revision: before.Revision, Password: &fake, Data: &pb.MailSetting{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}}})
	require.NoError(t, err)
	require.True(t, updated.HasPassword)
	require.Equal(t, "0042", updated.PasswordLastFour)
	require.Nil(t, updated.ProtoReflect().Descriptor().Fields().ByName("password"))
	_, err = r.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Revision: before.Revision, Password: &fake, Data: &pb.MailSetting{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}}})
	require.Error(t, err)
	id, err := r.ManagedSMTPID(ctx)
	require.NoError(t, err)
	require.NotZero(t, id)
	channels := &NotificationChannelRepo{systemSMTP: r}
	account, err := channels.GetDecryptedSmtpAccount(ctx, id)
	require.NoError(t, err)
	require.True(t, account.Password == fake)
	require.Equal(t, updated.GetHost(), account.Host)
	defaultAccount, err := channels.GetFirstEnabledEmailChannel(ctx)
	require.NoError(t, err)
	require.Equal(t, id, defaultAccount.ID)
	require.True(t, defaultAccount.Password == fake)
	require.Error(t, channels.checkSystemSMTPWrite(ctx, id))
	row, err := r.mailRow(ctx)
	require.NoError(t, err)
	require.NotNil(t, row.SecretCiphertext)
	require.False(t, *row.SecretCiphertext == fake)
	for _, value := range []any{"1trailing", "0", "4294967296", float64(1)} {
		_, err = valueJSONUint(value)
		require.Error(t, err)
	}
}
