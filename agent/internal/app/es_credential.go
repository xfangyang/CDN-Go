package app

import (
	"context"
	"path/filepath"
	"time"

	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/filebeat"
	"cdn-go/agent/internal/state"
)

// The key is delivered through the existing authenticated control channel and
// persisted independently of Filebeat installation. / M3-07，M3-10 接实际配置。
func (a *App) esCredentials(ctx context.Context, c *client.Client, store *state.Store, logDirectory func() string) error {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		value, e := c.ESCredential(callCtx)
		if e == nil {
			e = store.SaveESCredential(value)
			if e == nil && a.Config.FilebeatRoot != "" && logDirectory() != "" {
				manager := filebeat.Manager{Root: a.Config.FilebeatRoot}
				if a.Config.ManagedServices {
					manager.RotationFile = "/etc/logrotate.d/cdn-go"
					manager.AgentBinary = filepath.Join(a.Config.Root, "bin/cdn-agent")
					manager.ConfigPath = a.ConfigPath
				}
				e = manager.Apply(callCtx, value, logDirectory())
			}
			value.ApiKey = ""
		}
		cancel()
		if e != nil && ctx.Err() == nil && !client.ESUnconfigured(e) {
			a.report(e)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
