package data

import (
	admin "cdn-go/api/gen/go/admin/service/v1"
	pb "cdn-go/api/gen/go/notification_channel/service/v1"
	"context"
	"github.com/tx7do/go-utils/trans"
)

func (r *NotificationChannelRepo) SetSystemSMTP(repo *CustomerRepo) { r.systemSMTP = repo }
func (r *NotificationChannelRepo) checkSystemSMTPWrite(ctx context.Context, id uint32) error {
	if r.systemSMTP == nil {
		return nil
	}
	managed, err := r.systemSMTP.ManagedSMTPID(ctx)
	if err != nil {
		return err
	}
	if managed != 0 && managed == id {
		return admin.ErrorForbidden("configure system SMTP through the system settings page")
	}
	return nil
}
func (r *NotificationChannelRepo) systemSMTPAccount(ctx context.Context, id uint32) (*SmtpAccount, error) {
	cfg, err := r.systemSMTP.SMTP(ctx)
	if err != nil {
		return nil, err
	}
	return &SmtpAccount{ID: id, Host: cfg.Host, Port: cfg.Port, Username: cfg.Username, Password: cfg.Password, From: cfg.From, TlsMode: cfg.TlsMode, Enabled: true}, nil
}
func (r *NotificationChannelRepo) hydrateSystemSMTP(ctx context.Context, items []*pb.NotificationChannel) error {
	if r.systemSMTP == nil {
		return nil
	}
	id, err := r.systemSMTP.ManagedSMTPID(ctx)
	if err != nil {
		return err
	}
	if id == 0 {
		return nil
	}
	for _, item := range items {
		if item.GetId() != id {
			continue
		}
		cfg, err := r.systemSMTP.GetMail(ctx)
		if err != nil {
			return err
		}
		item.SmtpHost = cfg.Host
		item.SmtpPort = cfg.Port
		item.SmtpUsername = cfg.Username
		item.SmtpFrom = cfg.From
		item.HasPassword = trans.Ptr(cfg.HasPassword)
		item.PasswordLastFour = trans.Ptr(cfg.PasswordLastFour)
		mode := pb.NotificationChannel_TlsMode(pb.NotificationChannel_TlsMode_value[cfg.GetTlsMode()])
		item.SmtpTls = &mode
		item.Enabled = trans.Ptr(cfg.Configured)
	}
	return nil
}
