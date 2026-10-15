package task

import (
	"context"
	"errors"
	"github.com/hibiken/asynq"
	"time"
)

func (t *Tasks) Dispatch(ctx context.Context, _ *asynq.Task) error {
	ids, err := t.Repo.PendingMail(ctx, t.Now().UTC(), t.Config.BatchSize)
	if err != nil {
		return err
	}
	for _, id := range ids {
		job, err := NewMail(id)
		if err != nil {
			return err
		}
		err = t.Enqueue(ctx, job, asynq.Queue(Queue), asynq.Unique(55*time.Second), asynq.Timeout(45*time.Second), asynq.MaxRetry(0))
		if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
			return err
		}
	}
	return nil
}
func PeriodicTasks() []*asynq.Task {
	return []*asynq.Task{asynq.NewTask(DispatchType, nil), asynq.NewTask(OrderTimeoutType, nil), asynq.NewTask(CheckCleanupType, nil), asynq.NewTask(IdempotencyCleanupType, nil)}
}
func PeriodicOptions() []asynq.Option {
	return []asynq.Option{asynq.Queue(Queue), asynq.Unique(55 * time.Second), asynq.Timeout(45 * time.Second), asynq.MaxRetry(5)}
}
