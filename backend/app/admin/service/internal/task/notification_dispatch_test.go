package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type testSystemRepo struct {
	job           *biz.SystemNotificationJob
	claimErr      error
	checkErr      error
	reason        string
	finishErr     error
	finishReason  string
	finishSendErr error
	finished      bool
}

func (r *testSystemRepo) ClaimSystemNotification(context.Context, time.Time) (*biz.SystemNotificationJob, error) {
	job := r.job
	r.job = nil
	return job, r.claimErr
}
func (r *testSystemRepo) RecheckSystemNotification(context.Context, *biz.SystemNotificationJob) (string, error) {
	return r.reason, r.checkErr
}
func (r *testSystemRepo) FinishSystemNotification(ctx context.Context, _ *biz.SystemNotificationJob, _ time.Time, sendErr error, reason string) error {
	r.finished = true
	r.finishReason = reason
	r.finishSendErr = sendErr
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return r.finishErr
}

type testNotificationSender struct{ send func() error }

func (s testNotificationSender) Send(context.Context, biz.NotificationSnapshot) error {
	return s.send()
}
func TestM204WorkerRechecksBeforeEveryAttempt_U028(t *testing.T) {
	for _, kind := range []string{"CDN_NOTIFICATION", "LEGACY_NOTIFICATION"} {
		for _, mode := range []string{"success", "cancel", "recheck-failure", "send-failure", "finish-failure"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				repo := &testSystemRepo{job: &biz.SystemNotificationJob{Kind: kind}}
				calls := 0
				send := func() error {
					calls++
					if mode == "send-failure" {
						return errors.New("test-only-send-failure")
					}
					return nil
				}
				tasks := NewSystemTasks(repo, testNotificationSender{send: send}, func(context.Context, *biz.SystemNotificationJob) error { return send() })
				if mode == "cancel" {
					repo.reason = "CONTACT_CHANGED"
				}
				if mode == "recheck-failure" {
					repo.checkErr = errors.New("test-only-recheck-failure")
				}
				if mode == "finish-failure" {
					repo.finishErr = errors.New("test-only-finish-failure")
				}
				err := tasks.Dispatch(context.Background(), "", &struct{}{})
				require.Equal(t, mode == "cancel" || mode == "recheck-failure", calls == 0)
				require.True(t, repo.finished)
				require.Equal(t, mode == "recheck-failure" || mode == "send-failure" || mode == "finish-failure", err != nil)
				if mode == "cancel" {
					require.Equal(t, "CONTACT_CHANGED", repo.finishReason)
				}
			})
		}
	}
	repo := &testSystemRepo{claimErr: errors.New("test-only-claim-failure")}
	tasks := NewSystemTasks(repo, nil, nil)
	require.Error(t, tasks.Dispatch(context.Background(), "", &struct{}{}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, tasks.Dispatch(ctx, "", &struct{}{}))
}
func TestM204CompletionSurvivesWorkerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := &testSystemRepo{job: &biz.SystemNotificationJob{Kind: "CDN_NOTIFICATION"}}
	tasks := NewSystemTasks(repo, testNotificationSender{send: func() error { cancel(); return nil }}, nil)
	require.ErrorIs(t, tasks.Dispatch(ctx, "", &struct{}{}), context.Canceled)
	require.True(t, repo.finished)
	require.NoError(t, repo.finishSendErr)
}
