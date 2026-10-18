package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"time"
)

const SystemDispatchType = "cdn:system:dispatch"

type NotificationSender interface {
	Send(context.Context, biz.NotificationSnapshot) error
}
type SystemTasks struct {
	Repo   biz.SystemNotificationRepository
	Sender NotificationSender
	Legacy func(context.Context, *biz.SystemNotificationJob) error
	Now    func() time.Time
}

func NewSystemTasks(repo biz.SystemNotificationRepository, sender NotificationSender, legacy func(context.Context, *biz.SystemNotificationJob) error) *SystemTasks {
	return &SystemTasks{Repo: repo, Sender: sender, Legacy: legacy, Now: func() time.Time { return time.Now().UTC() }}
}

// Dispatch revalidates every attempt and persists state after cancellation. / U-028 每次实际发送前重验。
func (t *SystemTasks) Dispatch(ctx context.Context, _ string, _ *struct{}) error {
	for range 20 {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, err := t.Repo.ClaimSystemNotification(ctx, t.Now())
		if err != nil {
			return err
		}
		if job == nil {
			return nil
		}
		reason, sendErr := t.Repo.RecheckSystemNotification(ctx, job)
		if sendErr == nil && reason == "" {
			attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if job.Kind == "CDN_NOTIFICATION" {
				sendErr = t.Sender.Send(attemptCtx, job.Payload.Notification)
			} else {
				sendErr = t.Legacy(attemptCtx, job)
			}
			cancel()
		}
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		finishErr := t.Repo.FinishSystemNotification(finishCtx, job, t.Now(), sendErr, reason)
		cancel()
		if finishErr != nil {
			return finishErr
		}
		if sendErr != nil {
			return &biz.NotificationDeliveryError{Cause: sendErr}
		}
	}
	return nil
}
