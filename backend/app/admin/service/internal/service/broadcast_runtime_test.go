package service

import (
	"context"
	"errors"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"

	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	internalMessageV1 "cdn-go/api/gen/go/internal_message/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/task"
)

type failedBroadcastQueue struct{ err error }

func (q failedBroadcastQueue) NewTask(string, any, ...asynq.Option) error { return q.err }

// M0-08：广播投递故障直接返回，没有 API goroutine 回退。 / Broadcast enqueue failures return without API fan-out fallback.
func TestM008BroadcastProducerFailure(t *testing.T) {
	e := newNotifySeamEnv(t)
	want := errors.New("fake queue unavailable")
	e.im.RegisterTaskEnqueuer(failedBroadcastQueue{err: want})
	_, err := e.im.SendMessage(e.ctx, &internalMessageV1.SendMessageRequest{TargetAll: trans.Ptr(true), Title: trans.Ptr("test-only title"), Content: "test-only content"})
	require.ErrorIs(t, err, want)
	inbox, err := e.im.internalMessageRecipientRepo.List(e.ctx, &paginationV1.PagingRequest{})
	require.NoError(t, err)
	require.Empty(t, inbox.GetItems())
	require.Empty(t, e.pub.events)
}

type retryBroadcastUsers struct {
	data.UserRepo
	err error
}

func (r *retryBroadcastUsers) List(context.Context, *paginationV1.PagingRequest) (*identityV1.ListUserResponse, error) {
	if r.err != nil {
		err := r.err
		r.err = nil
		return nil, err
	}
	return &identityV1.ListUserResponse{Items: []*identityV1.User{{Id: trans.Ptr(uint32(42)), TenantId: trans.Ptr(uint32(0))}}, Total: 1}, nil
}

// M0-08：仓储失败触发重试，重复执行只产生一条收件记录。 / Repository failures trigger retry, while repeated execution creates only one recipient row.
func TestM008BroadcastRetryIsIdempotent(t *testing.T) {
	e := newNotifySeamEnv(t)
	want := errors.New("fake paged lookup failure")
	e.im.userRepo = &retryBroadcastUsers{err: want}
	message, err := e.im.internalMessageRepo.Create(e.ctx, &internalMessageV1.CreateInternalMessageRequest{Data: &internalMessageV1.InternalMessage{TenantId: trans.Ptr(uint32(0)), Title: trans.Ptr("test-only title"), Content: trans.Ptr("test-only content"), CreatedBy: trans.Ptr(uint32(1))}})
	require.NoError(t, err)
	payload := &task.BroadcastMessageTaskData{MessageId: message.GetId()}
	require.ErrorIs(t, e.im.AsyncBroadcastMessage(task.BroadcastMessageTaskType, payload), want)
	for range 2 {
		require.NoError(t, e.im.AsyncBroadcastMessage(task.BroadcastMessageTaskType, payload))
	}
	inbox, err := e.im.internalMessageRecipientRepo.List(inboxCtx(42, 0), &paginationV1.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, inbox.GetItems(), 1)
	require.Equal(t, message.GetId(), inbox.GetItems()[0].GetMessageId())
}
