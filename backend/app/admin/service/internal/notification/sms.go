package notification

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"fmt"
)

// SMSProvider is the extension boundary; no paid provider is selected in M2. / 仅适配接口，未配置不可假报成功。
type SMSProvider interface {
	Name() string
	Send(context.Context, string, string, string) error
}
type SMS struct {
	Provider   SMSProvider
	TemplateID string
}

func (s *SMS) Send(ctx context.Context, event biz.NotificationSnapshot) error {
	if s.Provider == nil || s.Provider.Name() == "" || s.TemplateID == "" {
		return fmt.Errorf("SMS_PROVIDER_UNAVAILABLE")
	}
	return s.Provider.Send(ctx, event.Target, s.TemplateID, event.Content)
}
