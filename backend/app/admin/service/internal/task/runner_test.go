package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
	"time"
)

type runnerRepo struct {
	mu                            sync.Mutex
	job                           *biz.TaskJob
	claimErr, checkErr, finishErr error
	stop                          bool
	result                        error
	reason                        string
	finished                      bool
}

func (f *runnerRepo) ClaimTask(context.Context, time.Time, []string) (*biz.TaskJob, error) {
	j := f.job
	f.job = nil
	return j, f.claimErr
}
func (f *runnerRepo) CheckpointTask(context.Context, *biz.TaskJob, time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stop, f.checkErr
}
func (f *runnerRepo) FinishTask(ctx context.Context, _ *biz.TaskJob, _ time.Time, err error, reason string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished = true
	f.result = err
	f.reason = reason
	return f.finishErr
}
func TestM205RunnerRegistryAndPersistence_R_TASK_01(t *testing.T) {
	for _, tt := range []struct {
		name   string
		runErr error
		reason string
	}{{"success", nil, ""}, {"retry", errors.New("test-only-secret"), ""}, {"eligibility", &biz.TaskCancellation{Reason: "SUBSCRIPTION_REVOKED"}, "SUBSCRIPTION_REVOKED"}} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &runnerRepo{job: &biz.TaskJob{ID: 1, Kind: "MAIL", Revision: 2}}
			registry := NewRegistry()
			require.Error(t, registry.Register("SHELL", func(context.Context, *biz.TaskJob) error { return nil }))
			require.Error(t, registry.Register("MAIL", nil))
			require.NoError(t, registry.Register("MAIL", func(context.Context, *biz.TaskJob) error { return tt.runErr }))
			require.Error(t, registry.Register("MAIL", func(context.Context, *biz.TaskJob) error { return nil }))
			runner := NewRunner(repo, registry)
			err := runner.Dispatch(context.Background(), "", nil)
			if tt.runErr != nil && tt.reason == "" {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "test-only-secret")
			} else {
				require.NoError(t, err)
			}
			require.True(t, repo.finished)
			require.Equal(t, tt.reason, repo.reason)
		})
	}
	require.Error(t, NewRegistry().Execute(context.Background(), &biz.TaskJob{Kind: "SHELL"}))
	r := NewRunner(&runnerRepo{claimErr: errors.New("test-only-claim")}, NewRegistry())
	require.Error(t, r.Dispatch(context.Background(), "", nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, r.Dispatch(ctx, "", nil), context.Canceled)
}
func TestM205RunningCancellationAndLostLease(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "cooperative_cancel", true: "lost_fence"}[lost], func(t *testing.T) {
			repo := &runnerRepo{stop: true}
			if lost {
				repo.checkErr = errors.New("test-only-fence-lost")
			}
			registry := NewRegistry()
			require.NoError(t, registry.Register("MAIL", func(ctx context.Context, _ *biz.TaskJob) error { <-ctx.Done(); return ctx.Err() }))
			runner := NewRunner(repo, registry)
			runner.PollInterval = time.Millisecond
			err := runner.Run(context.Background(), &biz.TaskJob{Kind: "MAIL"})
			if lost {
				require.Error(t, err)
				require.False(t, repo.finished)
			} else {
				require.NoError(t, err)
				require.True(t, repo.finished)
				require.Equal(t, "TASK_CANCELLED", repo.reason)
			}
		})
	}
	// A request timeout does not prevent bounded result persistence, nor mean a user cancellation.
	repo := &runnerRepo{}
	registry := NewRegistry()
	require.NoError(t, registry.Register("MAIL", func(ctx context.Context, _ *biz.TaskJob) error { <-ctx.Done(); return ctx.Err() }))
	runner := NewRunner(repo, registry)
	runner.AttemptTimeout = time.Millisecond
	require.Error(t, runner.Run(context.Background(), &biz.TaskJob{Kind: "MAIL"}))
	require.True(t, repo.finished)
	require.Empty(t, repo.reason)
	repo.finishErr = errors.New("test-only-db-down")
	require.Error(t, runner.Run(context.Background(), &biz.TaskJob{Kind: "MAIL"}))
}
func TestM205ExecutorPanicPersistsRetry(t *testing.T) {
	repo := &runnerRepo{}
	registry := NewRegistry()
	require.NoError(t, registry.Register("MAIL", func(context.Context, *biz.TaskJob) error { panic("test-only-sensitive-panic") }))
	runner := NewRunner(repo, registry)
	err := runner.Run(context.Background(), &biz.TaskJob{Kind: "MAIL"})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "test-only-sensitive-panic")
	require.True(t, repo.finished)
	require.NotNil(t, repo.result)
}

// R-LIC-05: a mode change cooperatively stops effects, persists waiting and does not become a failure/cancellation.
func TestM206RunningTaskPausesForReadOnly(t *testing.T) {
	repo := &runnerRepo{checkErr: biz.LicenseDenied()}
	registry := NewRegistry()
	require.NoError(t, registry.Register("MAIL", func(ctx context.Context, _ *biz.TaskJob) error { <-ctx.Done(); return ctx.Err() }))
	runner := NewRunner(repo, registry)
	runner.PollInterval = time.Millisecond
	require.NoError(t, runner.Run(t.Context(), &biz.TaskJob{Kind: "MAIL"}))
	require.True(t, repo.finished)
	var paused *biz.TaskPaused
	require.ErrorAs(t, repo.result, &paused)
	require.Empty(t, repo.reason)
}
