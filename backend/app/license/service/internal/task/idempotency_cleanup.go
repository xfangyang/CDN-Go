package task

import (
	"context"
	"github.com/hibiken/asynq"
)

func (t *Tasks) CleanupIdempotency(ctx context.Context, _ *asynq.Task) error {
	_, err := t.Repo.CleanupIdempotency(ctx, t.Now().UTC(), t.Config.BatchSize)
	return err
}
