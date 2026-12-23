package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	legacy "cdn-go/api/gen/go/notification/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/loginauditlog"
	"cdn-go/app/admin/service/internal/data/ent/notificationdelivery"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"testing"
	"time"
)

func m205Task(t *testing.T, r *SystemRepo, key string, opts biz.TaskOptions) uint64 {
	t.Helper()
	var id uint64
	require.NoError(t, r.transaction(context.Background(), func(ctx context.Context, tx *ent.Tx) error {
		sealed, err := r.secrets.Seal("master:mail-outbox:"+key, []byte(`{"to":"test-only-task@example.invalid","subject":"test-only-task","body":"test-only-body"}`))
		if err != nil {
			return err
		}
		row, err := tx.Outbox.Create().SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Now()).Save(ctx)
		if err != nil {
			return err
		}
		id = row.ID
		return RecordSystemTaskTx(ctx, tx, row, opts)
	}))
	return id
}
func TestM205TaskLifecycleAndLogs_R_TASK_01(t *testing.T) {
	runM205TaskLifecycle(t, NewSystemRepo(m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")))
}
func runM205TaskLifecycle(t *testing.T, r *SystemRepo) {
	ctx := context.Background()
	now := r.Now()
	r.Now = func() time.Time { return now }
	a := m205Task(t, r, "test-only-dependency", biz.TaskOptions{Priority: 1, ResourceType: "test-only", ResourceID: "42"})
	b := m205Task(t, r, "test-only-dependent", biz.TaskOptions{Priority: 100, DependsOn: []uint64{a}})
	job, err := r.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.Equal(t, a, job.ID, "higher-priority child waits for success")
	current, err := r.GetSystemTask(ctx, a)
	require.NoError(t, err)
	require.Equal(t, int32(1), current.Attempts)
	require.Zero(t, current.Failures)
	require.NoError(t, r.FinishTask(ctx, job, now, nil, ""))
	require.Error(t, r.FinishTask(ctx, job, now, errors.New("test-only-secret"), ""), "terminal state is fenced")
	child, err := r.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.Equal(t, b, child.ID)
	detail, err := r.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: b, Revision: child.Revision})
	require.NoError(t, err)
	require.Equal(t, "RUNNING", detail.Status)
	require.NotNil(t, detail.CancelRequestedAt)
	stop, err := r.CheckpointTask(ctx, child, now)
	require.NoError(t, err)
	require.True(t, stop)
	require.NoError(t, r.FinishTask(ctx, child, now, context.Canceled, "TASK_CANCELLED"))
	detail, err = r.GetSystemTask(ctx, b)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", detail.Status)
	// A completed effect wins over a racing cooperative cancellation request.
	success := m205Task(t, r, "test-only-success-race", biz.TaskOptions{})
	job, err = r.ClaimTask(ctx, now, []string{"MAIL"})
	require.NoError(t, err)
	require.Equal(t, success, job.ID)
	_, err = r.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: success, Revision: job.Revision})
	require.NoError(t, err)
	require.NoError(t, r.FinishTask(ctx, job, now, nil, ""))
	detail, err = r.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: success, Revision: 1})
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", detail.Status)
	// Pending/retry cancellation never dispatches, and dependency failure propagates.
	pending := m205Task(t, r, "test-only-pending-cancel", biz.TaskOptions{})
	blocked := m205Task(t, r, "test-only-parent-cancel", biz.TaskOptions{DependsOn: []uint64{pending}})
	_, err = r.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: pending, Revision: 99})
	require.Error(t, err)
	detail, err = r.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: pending, Revision: 1})
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", detail.Status)
	job, err = r.ClaimTask(ctx, now, []string{"MAIL"})
	require.NoError(t, err)
	require.Nil(t, job)
	detail, err = r.GetSystemTask(ctx, blocked)
	require.NoError(t, err)
	require.Equal(t, "TASK_DEPENDENCY_UNSUCCESSFUL", detail.LastError)
	// Expired lease recovery fences the old worker, without inventing a failure.
	lease := m205Task(t, r, "test-only-lease", biz.TaskOptions{})
	first, err := r.ClaimTask(ctx, now, []string{"MAIL"})
	require.NoError(t, err)
	require.Equal(t, lease, first.ID)
	job, err = r.ClaimTask(ctx, now.Add(biz.TaskLease-time.Nanosecond), []string{"MAIL"})
	require.NoError(t, err)
	require.Nil(t, job)
	now = now.Add(biz.TaskLease)
	second, err := r.ClaimTask(ctx, now, []string{"MAIL"})
	require.NoError(t, err)
	require.Equal(t, lease, second.ID)
	_, err = r.CheckpointTask(ctx, first, now)
	require.Error(t, err)
	require.Error(t, r.FinishTask(ctx, first, now, nil, ""))
	detail, err = r.GetSystemTask(ctx, lease)
	require.NoError(t, err)
	require.Nil(t, detail.FirstFailedAt)
	require.Zero(t, detail.Failures)
	require.NoError(t, r.FinishTask(ctx, second, now, errors.New("test-only-password must be hidden"), ""))
	detail, err = r.GetSystemTask(ctx, lease)
	require.NoError(t, err)
	require.Equal(t, "RETRY", detail.Status)
	require.NotContains(t, detail.String(), "test-only-password")
	require.Equal(t, int32(1), detail.Failures)
	firstFailure := now
	job, err = r.ClaimTask(ctx, firstFailure.Add(24*time.Hour-time.Nanosecond), []string{"MAIL"})
	require.NoError(t, err)
	require.NotNil(t, job)
	now = firstFailure.Add(24 * time.Hour)
	require.NoError(t, r.FinishTask(ctx, job, now, errors.New("test-only-failure"), ""))
	detail, err = r.GetSystemTask(ctx, lease)
	require.NoError(t, err)
	require.Equal(t, "FAILED", detail.Status)
	count, err := r.client.Outbox.Query().Where(outbox.EventKeyEQ(fmt.Sprintf("task-failed:%d", lease))).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	// Alert failure reaches a terminal state without producing another alert.
	alert, err := r.ClaimTask(ctx, now, []string{"INTERNAL_FANOUT"})
	require.NoError(t, err)
	require.NotNil(t, alert)
	require.NoError(t, r.FinishTask(ctx, alert, now, errors.New("test-only-alert-down"), ""))
	now = now.Add(24 * time.Hour)
	_, err = r.ClaimTask(ctx, now, []string{"INTERNAL_FANOUT"})
	require.NoError(t, err)
	count, err = r.client.Outbox.Query().Where(outbox.EventKeyEQ(fmt.Sprintf("task-failed:%d", alert.ID))).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	list, err := r.ListSystemTasks(ctx, &paging.PagingRequest{Page: ptr(uint32(1)), PageSize: ptr(uint32(100))})
	require.NoError(t, err)
	require.NotEmpty(t, list.Items)
	// R-TASK-01: 页面要求“新的在前”时，默认的优先级排序不能盖过它。
	newest, err := r.ListSystemTasks(ctx, &paging.PagingRequest{Page: ptr(uint32(1)), PageSize: ptr(uint32(100)), OrderBy: ptr(`["-id"]`)})
	require.NoError(t, err)
	require.Greater(t, len(newest.Items), 1)
	for i := 1; i < len(newest.Items); i++ {
		require.Greater(t, newest.Items[i-1].Id, newest.Items[i].Id)
	}
	_, err = r.GetSystemTask(ctx, 999999)
	require.Error(t, err)
	// Invalid dependencies and duplicate idempotency keys roll the entire transaction back.
	before, err := r.client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := tx.Outbox.Create().SetEventKey("test-only-invalid-dep").SetPayloadCiphertext("test-only-not-a-real-cipher").SetNextAttemptAt(now).Save(ctx)
		if e != nil {
			return e
		}
		return RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{DependsOn: []uint64{999999}})
	})
	require.Error(t, err)
	after, err := r.client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)
	m205AccountLogs(t, r)
	m205SweepDoesNotCancelPersistentRetries(t, r)
}
func m205SweepDoesNotCancelPersistentRetries(t *testing.T, r *SystemRepo) {
	ctx := appViewer.NewSystemViewerContext(context.Background())
	ch := legacy.Channel_EMAIL
	id, err := r.QueueLegacyNotification(ctx, &legacy.SendDirectNotificationRequest{EventType: legacy.EventType_PASSWORD_RESET_CODE, Target: "test-only-sweep@example.invalid", Title: "test-only-sweep", Content: "test-only-content", Channel: &ch}, ch)
	require.NoError(t, err)
	repo := NewNotificationDeliveryRepoForTest(crud.NewEntClient[*ent.Client](r.client, nil))
	count, err := repo.SweepStaleSending(ctx, time.Now().Add(time.Hour), "test-only-stale", 100)
	require.NoError(t, err)
	require.Zero(t, count)
	state, err := r.client.NotificationDelivery.Get(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, state.Status)
	require.Equal(t, notificationdelivery.StatusSending, *state.Status)
}
func m205AccountLogs(t *testing.T, r *SystemRepo) {
	ctx := appViewer.NewSystemViewerContext(context.Background())
	stamp := r.Now()
	for _, uid := range []uint32{101, 202} {
		_, err := r.client.LoginAuditLog.Create().SetTenantID(0).SetUserID(uid).SetActionType(loginauditlog.ActionTypeLogin).SetStatus(loginauditlog.StatusSuccess).SetCreatedAt(stamp).Save(ctx)
		require.NoError(t, err)
		_, err = r.client.OperationAuditLog.Create().SetTenantID(0).SetUserID(uid).SetAction(operationauditlog.ActionUpdate).SetSuccess(true).SetBeforeData(`{"secret":"test-only-sensitive"}`).SetCreatedAt(stamp).Save(ctx)
		require.NoError(t, err)
	}
	for _, login := range []bool{true, false} {
		list, err := r.ListAccountLogs(ctx, 101, &paging.PagingRequest{}, login)
		require.NoError(t, err)
		require.Equal(t, uint64(1), list.Total)
		row, err := r.GetAccountLog(ctx, 101, list.Items[0].Id, login)
		require.NoError(t, err)
		require.NotContains(t, row.String(), "test-only-sensitive")
		_, err = r.GetAccountLog(ctx, 202, row.Id, login)
		require.Error(t, err)
		_, err = r.ListAccountLogs(ctx, 101, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"userId":202}`}}, login)
		require.Error(t, err)
		_, err = r.ListAccountLogs(ctx, 101, &paging.PagingRequest{NoPaging: ptr(true)}, login)
		require.Error(t, err)
	}
	require.NoError(t, r.client.SystemTask.Query().Where(systemtask.FailureAlertEQ(true)).FirstX(ctx).Update().SetPriority(1).Exec(ctx))
}
func ptr[T any](v T) *T { return &v }
