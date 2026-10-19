package task

import "context"

// Dispatch is a wake-up handler with Asynq MaxRetry(0); all retries belong to the database.
func (r *Runner) Dispatch(ctx context.Context, _ string, _ *struct{}) error {
	for range 20 {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, err := r.Repo.ClaimTask(ctx, r.Now(), nil)
		if err != nil {
			return err
		}
		if job == nil {
			return nil
		}
		if err = r.Run(ctx, job); err != nil {
			return err
		}
	}
	return nil
}
