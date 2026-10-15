package task

import (
	"context"
	"github.com/hibiken/asynq"
)

func (t *Tasks) TimeoutOrders(ctx context.Context, _ *asynq.Task) error {
	_, err := t.Repo.TimeoutOrders(ctx, t.Now().UTC(), t.Config.BatchSize)
	return err
}
