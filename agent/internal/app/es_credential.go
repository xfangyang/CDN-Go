package app

import (
	"context"
	"time"

	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/state"
)

// The key is delivered through the existing authenticated control channel and
// persisted independently of Filebeat installation. / M3-07，M3-10 接实际配置。
func (a *App) esCredentials(ctx context.Context, c *client.Client, store *state.Store) error {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		value, e := c.ESCredential(callCtx)
		if e == nil {
			e = store.SaveESCredential(value)
			value.ApiKey = ""
		}
		cancel()
		if e != nil && ctx.Err() == nil {
			a.report(e)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
