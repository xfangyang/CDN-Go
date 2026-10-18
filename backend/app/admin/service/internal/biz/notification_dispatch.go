package biz

import (
	legacy "cdn-go/api/gen/go/notification/service/v1"
	"context"
	"time"
)

type SystemPayload struct {
	Notification NotificationSnapshot
	Legacy       *legacy.SendDirectNotificationRequest
	DeliveryID   uint32
	MessageID    uint32
	Recipients   []uint32
	Broadcast    bool
}
type SystemNotificationJob struct {
	ID       uint64
	Revision uint64
	Kind     string
	Attempts int32
	Payload  SystemPayload
}
type SystemNotificationRepository interface {
	ClaimSystemNotification(context.Context, time.Time) (*SystemNotificationJob, error)
	RecheckSystemNotification(context.Context, *SystemNotificationJob) (string, error)
	FinishSystemNotification(context.Context, *SystemNotificationJob, time.Time, error, string) error
}
