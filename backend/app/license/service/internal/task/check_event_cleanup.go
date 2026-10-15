package task

import (
	"context"
	"github.com/hibiken/asynq"
)

func (t *Tasks) CleanupChecks(ctx context.Context, _ *asynq.Task) error {
	_, err := t.Repo.CleanupCheckEvents(ctx, t.Now().UTC().Add(-t.Config.EventRetention), t.Config.BatchSize)
	return err
}
