package service

import (
	internalMessageV1 "cdn-go/api/gen/go/internal_message/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/task"
	"context"
	"fmt"
)

// DeliverSystemOutbox is only wired into the task process. / API 不能执行投递。
func (s *InternalMessageService) DeliverSystemOutbox(ctx context.Context, job *biz.SystemNotificationJob) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	if job.Kind != "INTERNAL_FANOUT" {
		return fmt.Errorf("UNKNOWN_NOTIFICATION_TASK")
	}
	if job.Payload.Broadcast {
		return s.AsyncBroadcastMessageWithContext(ctx, task.BroadcastMessageTaskType, &task.BroadcastMessageTaskData{MessageId: job.Payload.MessageID})
	}
	msg, err := s.internalMessageRepo.Get(ctx, &internalMessageV1.GetInternalMessageRequest{QueryBy: &internalMessageV1.GetInternalMessageRequest_Id{Id: job.Payload.MessageID}})
	if err != nil {
		return err
	}
	for _, uid := range job.Payload.Recipients {
		if err = s.deliverViaNotifier(ctx, msg.GetId(), uid, msg.GetCreatedBy(), msg.GetTitle(), msg.GetContent()); err != nil {
			return err
		}
	}
	return nil
}
func (s *NotificationService) DeliverSystemOutbox(ctx context.Context, job *biz.SystemNotificationJob) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	req := job.Payload.Legacy
	if job.Kind != "LEGACY_NOTIFICATION" || req == nil {
		return fmt.Errorf("UNKNOWN_NOTIFICATION_TASK")
	}
	sender, ok := s.channels.Sender(req.GetChannel())
	if !ok {
		return fmt.Errorf("NOTIFICATION_CHANNEL_UNAVAILABLE")
	}
	_, err := s.deliver(ctx, job.Payload.DeliveryID, req, sender)
	return err
}
