package data

import (
	pb "cdn-go/api/gen/go/notification_channel/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"fmt"
	"github.com/tx7do/go-utils/trans"
)

func channelSecretAAD(id uint32, kind string) string {
	return fmt.Sprintf("master:notification-channel:%d:%s", id, kind)
}

func (r *NotificationChannelRepo) sealSecret(id uint32, kind, value string) (string, error) {
	if r.secrets == nil {
		return "", fmt.Errorf("notification channel keyring is required")
	}
	return r.secrets.Seal(channelSecretAAD(id, kind), []byte(value))
}

func (r *NotificationChannelRepo) openSecret(id uint32, kind, value string) (string, error) {
	if r.secrets == nil {
		return "", fmt.Errorf("notification channel keyring is required")
	}
	plain, err := r.secrets.Open(channelSecretAAD(id, kind), value)
	defer clear(plain)
	return string(plain), err
}

func secretLastFour(value string) string {
	runes := []rune(value)
	if len(runes) < 4 {
		return ""
	}
	return string(runes[len(runes)-4:])
}

func (r *NotificationChannelRepo) fillSecretMetadata(dto *pb.NotificationChannel, row *ent.NotificationChannel) error {
	dto.HasPassword, dto.HasWebhookSecret, dto.HasWebhookUrl = trans.Ptr(row.SMTPPassword != nil), trans.Ptr(row.WebhookSecret != nil), trans.Ptr(row.WebhookURL != nil)
	for _, field := range []struct {
		kind   string
		value  *string
		suffix **string
	}{{"smtp", row.SMTPPassword, &dto.PasswordLastFour}, {"webhook", row.WebhookSecret, &dto.WebhookSecretLastFour}, {"url", row.WebhookURL, &dto.WebhookUrlLastFour}} {
		if field.value == nil {
			continue
		}
		plain, err := r.openSecret(row.ID, field.kind, *field.value)
		if err != nil {
			return err
		}
		*field.suffix = trans.Ptr(secretLastFour(plain))
	}
	return nil
}
