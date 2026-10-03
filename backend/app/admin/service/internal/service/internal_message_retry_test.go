package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"

	internalMessageV1 "cdn-go/api/gen/go/internal_message/service/v1"
	notificationV1 "cdn-go/api/gen/go/notification/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/internalmessagerecipient"
	"cdn-go/pkg/task"
)

// M0-08：收件成功后台账失败可重试，且不得覆盖已读状态。 / Retry a failed ledger write without replacing the delivered or read recipient.
func TestM008DirectedMessageRetriesAfterLedgerFailure(t *testing.T) {
	e := newNotifySeamEnv(t)
	queue := &notificationEnqueuer{}
	e.notifier.RegisterProducerOnly(queue)
	_, err := e.im.SendMessage(e.ctx, &internalMessageV1.SendMessageRequest{
		Title: trans.Ptr("test-only retry"), Content: "test-only content", RecipientUserId: trans.Ptr(uint32(42)),
	})
	require.NoError(t, err)
	require.Len(t, queue.calls, 1)
	payload := queue.calls[0].data
	fired := (&notificationSvcEnv{client: e.client}).armRecordWriteFailure(t)
	err = e.notifier.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, payload)
	require.ErrorContains(t, err, "mark notification delivery result failed")
	require.True(t, fired())
	first, err := e.client.InternalMessageRecipient.Query().Only(e.ctx)
	require.NoError(t, err)
	ledger, err := e.notifier.deliveryRepo.Get(e.ctx, payload.DeliveryId)
	require.NoError(t, err)
	require.Equal(t, notificationV1.DeliveryStatus_SENDING, ledger.GetStatus())
	require.Equal(t, uint32(1), ledger.GetAttempts())

	// 首次投递后用户已读；重试不能把它重置为未读。 / A read made after delivery must survive the retry.
	readAt := time.Now().UTC().Truncate(time.Microsecond)
	_, err = e.client.InternalMessageRecipient.UpdateOneID(first.ID).SetStatus(internalmessagerecipient.StatusRead).SetReadAt(readAt).Save(e.ctx)
	require.NoError(t, err)
	require.NoError(t, e.notifier.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, payload))
	after, err := e.client.InternalMessageRecipient.Query().Only(e.ctx)
	require.NoError(t, err)
	require.Equal(t, first.ID, after.ID)
	require.Equal(t, first.CreatedAt, after.CreatedAt)
	require.Equal(t, first.ReceivedAt, after.ReceivedAt)
	require.Equal(t, internalmessagerecipient.StatusRead, *after.Status)
	require.True(t, readAt.Equal(*after.ReadAt))
	require.Equal(t, "READ", ssePayloadAt(t, e.pub, 1)["status"])
	ledger, err = e.notifier.deliveryRepo.Get(e.ctx, payload.DeliveryId)
	require.NoError(t, err)
	require.Equal(t, notificationV1.DeliveryStatus_SENT, ledger.GetStatus())
	require.Equal(t, uint32(2), ledger.GetAttempts())

	// 结算后的再次重投既不增加尝试次数也不重复推送。 / Settled redelivery changes neither attempts nor live events.
	require.NoError(t, e.notifier.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, payload))
	ledger, err = e.notifier.deliveryRepo.Get(e.ctx, payload.DeliveryId)
	require.NoError(t, err)
	require.Equal(t, uint32(2), ledger.GetAttempts())
	require.Len(t, e.pub.events, 2)
}

// M0-08：幂等插入只处理唯一键冲突，真实写入故障仍触发重试。 / Idempotency must not suppress a real insert failure.
func TestM008DirectedMessageRecipientFailureStillRetries(t *testing.T) {
	e := newNotifySeamEnv(t)
	queue := &notificationEnqueuer{}
	e.notifier.RegisterProducerOnly(queue)
	_, err := e.im.SendMessage(e.ctx, &internalMessageV1.SendMessageRequest{
		Title: trans.Ptr("test-only retry"), Content: "test-only content", RecipientUserId: trans.Ptr(uint32(42)),
	})
	require.NoError(t, err)
	require.Len(t, queue.calls, 1)
	fired := false
	e.client.InternalMessageRecipient.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if !fired && mutation.Op() == ent.OpCreate {
				fired = true
				return nil, errors.New("test-only recipient write failure")
			}
			return next.Mutate(ctx, mutation)
		})
	})
	payload := queue.calls[0].data
	require.ErrorContains(t, e.notifier.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, payload), "insert internal message recipient failed")
	require.True(t, fired)
	count, err := e.client.InternalMessageRecipient.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	ledger, err := e.notifier.deliveryRepo.Get(e.ctx, payload.DeliveryId)
	require.NoError(t, err)
	require.Equal(t, notificationV1.DeliveryStatus_SENDING, ledger.GetStatus())
	require.Equal(t, uint32(1), ledger.GetAttempts())
	require.Empty(t, e.pub.events)
	require.NoError(t, e.notifier.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, payload))
	ledger, err = e.notifier.deliveryRepo.Get(e.ctx, payload.DeliveryId)
	require.NoError(t, err)
	require.Equal(t, notificationV1.DeliveryStatus_SENT, ledger.GetStatus())
	require.Equal(t, uint32(2), ledger.GetAttempts())
	count, err = e.client.InternalMessageRecipient.Query().Count(e.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}
