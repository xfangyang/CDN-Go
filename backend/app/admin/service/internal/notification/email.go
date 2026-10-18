package notification

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/mailer"
	"context"
)

type SMTPSource interface {
	SMTP(context.Context) (mailer.SmtpConfig, error)
}
type Email struct {
	Source   SMTPSource
	SendMail func(context.Context, mailer.SmtpConfig, []string, string, string) error
}

func NewEmail(source SMTPSource) *Email { return &Email{Source: source, SendMail: mailer.SendMail} }
func (s *Email) Send(ctx context.Context, event biz.NotificationSnapshot) error {
	cfg, err := s.Source.SMTP(ctx)
	if err != nil {
		return err
	}
	return s.SendMail(ctx, cfg, []string{event.Target}, event.Title, event.Content)
}
