package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"fmt"
	"slices"
	"strings"
)

var NotificationTypes = []string{"PACKAGE_EXPIRY", "TRAFFIC_EXHAUSTED", "PROTECTION_SWITCH", "BANDWIDTH_EXCEEDED", "CONNECTION_EXCEEDED", "CERT_EXPIRY"}

func NotificationType(value pb.MessageType) (string, error) {
	name := strings.TrimPrefix(value.String(), "MESSAGE_TYPE_")
	if !slices.Contains(NotificationTypes, name) {
		return "", CustomerError("INVALID_MESSAGE_TYPE")
	}
	return name, nil
}
func NotificationTypeEnum(value string) pb.MessageType {
	return pb.MessageType(pb.MessageType_value["MESSAGE_TYPE_"+value])
}

// DeliveryEligibility separates saved consent from current capability. / U-028 保存成功不表示可送达。
func DeliveryEligibility(enabled bool, contact string, verified, available bool) string {
	if !enabled {
		return "UNSUBSCRIBED"
	}
	if contact == "" {
		return "CONTACT_UNBOUND"
	}
	if !verified {
		return "CONTACT_UNVERIFIED"
	}
	if !available {
		return "CHANNEL_UNAVAILABLE"
	}
	return ""
}

type NotificationSnapshot struct {
	EventKey          string
	UserID            uint64
	MessageType       string
	Channel           string
	Target            string
	ContactProof      string
	ConsentGeneration uint64
	Title             string
	Content           string
	UserPackageID     *uint64
	SiteID            *uint64
}

// NotificationCancellation rejects stale consent even after re-enabling. / 退订后重开不复活旧任务。
func NotificationCancellation(snapshot NotificationSnapshot, enabled bool, target, proof string, generation uint64) string {
	if !enabled || snapshot.ConsentGeneration != generation {
		return "SUBSCRIPTION_REVOKED"
	}
	if target == "" || proof == "" {
		return "CONTACT_UNVERIFIED"
	}
	if target != snapshot.Target || proof != snapshot.ContactProof {
		return "CONTACT_CHANGED"
	}
	return ""
}
func ValidateNotification(s NotificationSnapshot) error {
	if s.UserID == 0 || s.EventKey == "" || len(s.EventKey) > 200 || !slices.Contains(NotificationTypes, s.MessageType) || !slices.Contains([]string{"EMAIL", "SMS"}, s.Channel) || strings.TrimSpace(s.Title) == "" || len(s.Title) > 200 || len(s.Content) > 65536 || strings.ContainsAny(s.Title, "\r\n") {
		return CustomerError("INVALID_NOTIFICATION")
	}
	return nil
}
func MaskNotificationTarget(target string) string {
	if at := strings.LastIndex(target, "@"); at > 0 {
		return target[:1] + "***" + target[at:]
	}
	if len(target) > 4 {
		return "***" + target[len(target)-4:]
	}
	return "***"
}

type NotificationDeliveryError struct{ Cause error }

func (*NotificationDeliveryError) Error() string {
	return "NOTIFICATION_DELIVERY_FAILED: retry persisted"
}
func (e *NotificationDeliveryError) Unwrap() error { return e.Cause }
func NotificationAAD(key string) string            { return fmt.Sprintf("master:system-outbox:%s", key) }
