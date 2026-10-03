package service

import (
	"context"
	"errors"
	"testing"

	internalMessageV1 "cdn-go/api/gen/go/internal_message/service/v1"
	notificationV1 "cdn-go/api/gen/go/notification/service/v1"
	"cdn-go/pkg/task"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// M0-08：API 即使规则为同步也只入队，队列故障不调用发送器。 / API processes enqueue even synchronous rules and never deliver on queue failure.
func TestM008NotificationProducerOnly(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "enqueue", true: "failure"}[fail], func(t *testing.T) {
			e := newDispatchEnv(t)
			e.svc.RegisterProducerOnly(e.queue)
			want := errors.New("fake queue failure")
			if fail {
				e.queue.err = want
			}
			request := directReq(notificationV1.EventType_CHANNEL_TEST_EMAIL)
			result, err := e.svc.SendDirect(e.ctx, request)
			require.Empty(t, e.email.calls)
			if fail {
				require.ErrorIs(t, err, want)
				require.Equal(t, notificationV1.DeliveryStatus_FAILED, result.GetStatus())
			} else {
				require.NoError(t, err)
				require.Equal(t, notificationV1.DeliveryStatus_SENDING, result.GetStatus())
				require.Len(t, e.queue.calls, 1)
				// 后台结算之后重复投递不重复发送。 / Redelivery skips an already settled ledger row.
				require.NoError(t, e.svc.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, e.payload(t, 0)))
				require.NoError(t, e.svc.AsyncNotificationDispatch(context.Background(), task.NotificationDispatchTaskType, e.payload(t, 0)))
				require.Len(t, e.email.calls, 1)
			}
		})
	}
}

// M0-08：定向消息入队失败由 HTTP 服务方法返回，不能只写失败台账再成功应答。 / Directed-message enqueue failures propagate through the service response.
func TestM008DirectedMessageProducerFailure(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		t.Run(map[bool]string{false: "single", true: "multiple"}[multiple], func(t *testing.T) {
			e := newNotifySeamEnv(t)
			want := errors.New("fake directed queue failure")
			e.notifier.RegisterProducerOnly(&notificationEnqueuer{err: want})
			request := &internalMessageV1.SendMessageRequest{Title: trans.Ptr("test-only title"), Content: "test-only content"}
			if multiple {
				request.TargetUserIds = []uint32{42, 43}
			} else {
				request.RecipientUserId = trans.Ptr(uint32(42))
			}
			_, err := e.im.SendMessage(e.ctx, request)
			require.ErrorIs(t, err, want)
			require.Empty(t, e.pub.events)
			for _, delivery := range e.deliveries(t) {
				require.Equal(t, notificationV1.DeliveryStatus_FAILED, delivery.GetStatus())
			}
		})
	}
}
