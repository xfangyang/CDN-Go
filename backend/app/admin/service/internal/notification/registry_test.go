package notification

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/mailer"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
)

type testSMTPSource struct{ err error }

func (s testSMTPSource) SMTP(context.Context) (mailer.SmtpConfig, error) {
	return mailer.SmtpConfig{Host: "test-only.invalid", Port: 2525, From: "test-only@example.invalid"}, s.err
}

type testSMS struct{ calls int }

func (*testSMS) Name() string                                         { return "test-only" }
func (s *testSMS) Send(context.Context, string, string, string) error { s.calls++; return nil }
func TestM204DeliveryAdaptersNeverFakeSuccess(t *testing.T) {
	registry := NewRegistry()
	event := biz.NotificationSnapshot{Channel: "EMAIL", Target: "test-only@example.invalid", Title: "Test-only", Content: "Test-only"}
	require.Error(t, registry.Send(context.Background(), event))
	email := NewEmail(testSMTPSource{})
	calls := 0
	email.SendMail = func(_ context.Context, cfg mailer.SmtpConfig, to []string, title, body string) error {
		calls++
		require.Equal(t, "test-only.invalid", cfg.Host)
		require.Equal(t, []string{event.Target}, to)
		return errors.New("test-only-smtp-unavailable")
	}
	registry.Register("EMAIL", email)
	require.Error(t, registry.Send(context.Background(), event))
	require.Equal(t, 1, calls)
	email.Source = testSMTPSource{err: errors.New("test-only-config-unavailable")}
	require.Error(t, registry.Send(context.Background(), event))
	require.Equal(t, 1, calls)
	sms := &SMS{}
	require.Error(t, sms.Send(context.Background(), event))
	adapter := &testSMS{}
	sms.Provider = adapter
	require.Error(t, sms.Send(context.Background(), event))
	sms.TemplateID = "test-only-template"
	require.NoError(t, sms.Send(context.Background(), event))
	require.Equal(t, 1, adapter.calls)
}
