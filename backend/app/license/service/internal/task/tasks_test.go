package task

import (
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"context"
	"errors"
	"fmt"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type taskRepo struct {
	biz.TaskRepository
	pending   []uint64
	job       *biz.MailJob
	fail      error
	completed error
	limits    []int
	cutoffs   []time.Time
}

func (r *taskRepo) PendingMail(context.Context, time.Time, int) ([]uint64, error) {
	return r.pending, r.fail
}
func (r *taskRepo) LeaseMail(context.Context, uint64, time.Time, time.Duration) (*biz.MailJob, error) {
	return r.job, r.fail
}
func (r *taskRepo) CompleteMail(_ context.Context, _ *biz.MailJob, _ time.Time, err error) error {
	r.completed = err
	return r.fail
}
func (r *taskRepo) TimeoutOrders(_ context.Context, before time.Time, limit int) (int, error) {
	r.limits = append(r.limits, limit)
	r.cutoffs = append(r.cutoffs, before)
	return 1, r.fail
}
func (r *taskRepo) CleanupCheckEvents(c context.Context, before time.Time, limit int) (int, error) {
	return r.TimeoutOrders(c, before, limit)
}
func (r *taskRepo) CleanupIdempotency(c context.Context, before time.Time, limit int) (int, error) {
	return r.TimeoutOrders(c, before, limit)
}

// M1-05/R-TASK-01/U-011: ID-only queues, error propagation and exact cleanup cutoffs/batch size.
func TestM105TaskDispatchAndFailureSemantics(t *testing.T) {
	now := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	repo := &taskRepo{pending: []uint64{1, 2}, job: &biz.MailJob{ID: 1}}
	sent := 0
	tasks := &Tasks{Repo: repo, Now: func() time.Time { return now }, Config: Config{EventRetention: 90 * 24 * time.Hour, BatchSize: 7}, Send: func(context.Context, *biz.MailJob) error { sent++; return nil }}
	tasks.Enqueue = func(_ context.Context, job *asynq.Task, opts ...asynq.Option) error {
		require.Equal(t, MailType, job.Type())
		require.NotEmpty(t, opts)
		require.NotContains(t, string(job.Payload()), "Body")
		return asynq.ErrDuplicateTask
	}
	require.NoError(t, tasks.Dispatch(t.Context(), nil))
	job, err := NewMail(1)
	require.NoError(t, err)
	require.NoError(t, tasks.Mail(t.Context(), job))
	require.Equal(t, 1, sent)
	require.Nil(t, repo.completed)
	failure := fmt.Errorf("TEST ONLY original SMTP error")
	tasks.Send = func(context.Context, *biz.MailJob) error { return failure }
	err = tasks.Mail(t.Context(), job)
	require.ErrorIs(t, err, failure)
	require.NotContains(t, err.Error(), failure.Error())
	require.ErrorIs(t, repo.completed, failure)
	repo.job = nil
	require.NoError(t, tasks.Mail(t.Context(), job))
	require.Error(t, tasks.Mail(t.Context(), asynq.NewTask(MailType, []byte("invalid"))))
	require.Error(t, tasks.Mail(t.Context(), asynq.NewTask(MailType, []byte(`{"id":"0"}`))))
	require.NoError(t, tasks.TimeoutOrders(t.Context(), nil))
	require.NoError(t, tasks.CleanupChecks(t.Context(), nil))
	require.NoError(t, tasks.CleanupIdempotency(t.Context(), nil))
	require.Equal(t, []int{7, 7, 7}, repo.limits)
	require.Equal(t, []time.Time{now, now.Add(-90 * 24 * time.Hour), now}, repo.cutoffs)
	repo.fail = failure
	require.ErrorIs(t, tasks.Dispatch(t.Context(), nil), failure)
	require.ErrorIs(t, tasks.TimeoutOrders(t.Context(), nil), failure)
	require.ErrorIs(t, tasks.CleanupChecks(t.Context(), nil), failure)
	require.ErrorIs(t, tasks.CleanupIdempotency(t.Context(), nil), failure)
	require.ErrorIs(t, tasks.Mail(t.Context(), job), failure)
	repo.fail = nil
	tasks.Enqueue = func(context.Context, *asynq.Task, ...asynq.Option) error { return failure }
	require.ErrorIs(t, tasks.Dispatch(t.Context(), nil), failure)
	require.Len(t, PeriodicTasks(), 4)
	require.False(t, errors.Is(failure, asynq.ErrDuplicateTask))
}
func TestM105TaskConfigRejectsInvalidRetention(t *testing.T) {
	for _, name := range []string{"CDN_LICENSE_ORDER_TIMEOUT", "CDN_LICENSE_ACTIVATION_CODE_TTL", "CDN_LICENSE_CHECK_EVENT_RETENTION", "CDN_LICENSE_TASK_BATCH_SIZE"} {
		for _, value := range []string{"0", "bad", "-1"} {
			t.Run(name+value, func(t *testing.T) { t.Setenv(name, value); _, err := LoadConfig(); require.Error(t, err) })
		}
	}
	t.Setenv("CDN_LICENSE_ORDER_TIMEOUT", "48h")
	t.Setenv("CDN_LICENSE_ACTIVATION_CODE_TTL", "1h")
	t.Setenv("CDN_LICENSE_CHECK_EVENT_RETENTION", "720h")
	t.Setenv("CDN_LICENSE_TASK_BATCH_SIZE", "2")
	cfg, err := LoadConfig()
	require.NoError(t, err)
	require.Equal(t, Config{OrderTimeout: 48 * time.Hour, CodeTTL: time.Hour, EventRetention: 720 * time.Hour, BatchSize: 2, SessionIdle: auth.SessionIdle, SessionMax: auth.SessionMax}, cfg)
}
