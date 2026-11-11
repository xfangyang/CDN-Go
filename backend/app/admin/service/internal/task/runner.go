package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/routepolicy"
	"context"
	"errors"
	"fmt"
	"time"
)

type Runner struct {
	Repo           biz.TaskRepository
	Registry       *Registry
	Now            func() time.Time
	PollInterval   time.Duration
	AttemptTimeout time.Duration
}

func NewRunner(repo biz.TaskRepository, registry *Registry) *Runner {
	return &Runner{Repo: repo, Registry: registry, Now: func() time.Time { return time.Now().UTC() }, PollInterval: time.Second, AttemptTimeout: 30 * time.Second}
}

// Run renews the fence and observes cancellation while an executor cooperatively stops.
func (r *Runner) Run(ctx context.Context, job *biz.TaskJob) error {
	ctx = biz.WithTaskLifecycle(ctx)
	if job.Recovery {
		ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	}
	attemptCtx, cancel := context.WithTimeout(ctx, r.AttemptTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.execute(attemptCtx, job) }()
	ticker := time.NewTicker(r.PollInterval)
	defer ticker.Stop()
	stopped := false
	paused := false
	var checkpointErr error
	var runErr error
	for {
		select {
		case runErr = <-done:
			goto finished
		case <-ticker.C:
			if checkpointErr != nil || paused {
				continue
			}
			checkCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			stop, err := r.Repo.CheckpointTask(checkCtx, job, r.Now())
			release()
			if biz.IsLicenseReadOnly(err) {
				paused = true
				cancel()
			} else if err != nil {
				checkpointErr = err
				cancel()
			} else if stop {
				stopped = true
				cancel()
			}
		}
	}
finished:
	if checkpointErr != nil {
		return checkpointErr
	} // A lost fence cannot publish any result.
	if paused && runErr != nil {
		runErr = &biz.TaskPaused{}
	}
	reason := ""
	var cancellation *biz.TaskCancellation
	if errors.As(runErr, &cancellation) {
		reason = cancellation.Reason
	} else if stopped && errors.Is(runErr, context.Canceled) {
		reason = "TASK_CANCELLED"
	}
	finishCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer release()
	if err := r.Repo.FinishTask(finishCtx, job, r.Now(), runErr, reason); err != nil {
		return err
	}
	var pause *biz.TaskPaused
	var deferred *biz.TaskDeferred
	if runErr != nil && reason == "" && !errors.As(runErr, &pause) && ((job.Kind != biz.NodeLifecycleTask && job.Kind != biz.NodeUpgradeTask && job.Kind != biz.DNSRecordTaskType && job.Kind != biz.MonitorConvergeTask && job.Kind != biz.PackageDNSJob) || !errors.As(runErr, &deferred)) && !biz.IsLicenseReadOnly(runErr) {
		return &biz.TaskExecutionError{Cause: runErr}
	}
	return nil
}

// The executor runs in a goroutine so cancellation can be observed; Asynq's caller cannot recover its panic.
func (r *Runner) execute(ctx context.Context, job *biz.TaskJob) (err error) {
	defer func() {
		if failure := recover(); failure != nil {
			err = &biz.TaskExecutionError{Cause: fmt.Errorf("executor panic: %v", failure)}
		}
	}()
	return r.Registry.Execute(ctx, job)
}
