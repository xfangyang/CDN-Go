package service

import (
	internalMessageV1 "cdn-go/api/gen/go/internal_message/service/v1"
	notificationV1 "cdn-go/api/gen/go/notification/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/channel"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/task"
	"context"
	"errors"
	"fmt"
	"github.com/tx7do/go-utils/trans"
	"time"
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
	receipt, sendErr := sender.Send(ctx, &channel.SendRequest{Target: req.GetTarget(), Title: req.GetTitle(), Content: req.GetContent(), EventType: req.GetEventType(), ChannelID: req.GetChannelId(), RecipientUserID: req.GetRecipientUserId(), OperatorUserID: req.GetOperatorUserId(), RelatedID: req.GetRelatedId()})
	outcome := &data.DeliveryOutcome{Status: notificationV1.DeliveryStatus_SENT, Attempts: trans.Ptr(uint32(job.Attempts)), ChannelID: pickedChannelId(receipt)}
	if sendErr != nil {
		outcome.Status = notificationV1.DeliveryStatus_FAILED
		outcome.LastError = "NOTIFICATION_DELIVERY_FAILED"
	} else {
		now := time.Now().UTC()
		outcome.SentAt = &now
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(sendErr, s.markResult(finishCtx, job.Payload.DeliveryID, outcome))
}
