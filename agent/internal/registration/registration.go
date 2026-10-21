package registration

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"errors"
	"time"
)

// Register retries the durable request verbatim; no attempt generates a fresh identity. / R-AGENT-01/02。
func Register(ctx context.Context, store *state.Store, identity *state.Identity, pending *pb.RegisterRequest, c *client.Client, report func(error)) error {
	delay := time.Second
	for {
		response, err := c.Register(ctx, pending)
		if err == nil {
			return store.Registered(identity, response)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var failure *client.Failure
		if errors.As(err, &failure) && (failure.Status == 400 || failure.Status == 401 || failure.Status == 409) {
			return err
		}
		if report != nil {
			report(err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if delay < 30*time.Second {
			delay *= 2
			if delay > 30*time.Second {
				delay = 30 * time.Second
			}
		}
	}
}
