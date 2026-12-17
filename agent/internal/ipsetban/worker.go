package ipsetban

import (
	"context"
	"slices"
	"time"

	"cdn-go/pkg/firewallsetting"
)

// Events is where the queued bans come from.
type Events interface {
	DrainBans(ctx context.Context, limit int) ([]Event, error)
}

// Sets is what the worker does to the kernel.
type Sets interface {
	Ensure(ctx context.Context) error
	AddBans(ctx context.Context, bans []Ban) error
	ReplaceBlacklist(ctx context.Context, entries []string) error
}

// Worker moves the node's bans into the kernel and keeps the global blacklist in step with
// the applied firewall settings.
type Worker struct {
	Events Events
	Sets   Sets
	// Firewall returns the applied settings, false when the master configured none.
	Firewall func() (firewallsetting.CC, bool)
	Interval time.Duration
	Report   func(error)

	ready     bool
	blacklist []string
	synced    bool
}

func (w *Worker) report(err error) {
	if err != nil && w.Report != nil {
		w.Report(err)
	}
}

// Step runs one round: it prepares the sets once, replaces the blacklist when the settings
// changed, and installs the queued bans.
func (w *Worker) Step(ctx context.Context) {
	cc, configured := w.Firewall()
	wanted := configured && cc.Enabled && cc.NeedsIPSet()
	if !wanted && !w.synced {
		return
	}
	if !w.ready {
		if err := w.Sets.Ensure(ctx); err != nil {
			w.report(err)
			return
		}
		w.ready = true
	}
	list := []string{}
	if wanted {
		list = cc.Blacklist
	}
	if !w.synced || !slices.Equal(list, w.blacklist) {
		if err := w.Sets.ReplaceBlacklist(ctx, list); err != nil {
			w.report(err)
		} else {
			w.blacklist, w.synced = slices.Clone(list), true
		}
	}
	if !wanted {
		return
	}
	events, err := w.Events.DrainBans(ctx, 500)
	if err != nil {
		w.report(err)
		return
	}
	bans := make([]Ban, 0, len(events))
	for _, event := range events {
		bans = append(bans, Ban{Network: event.Network, Seconds: event.Seconds})
	}
	if len(bans) > 0 {
		w.report(w.Sets.AddBans(ctx, bans))
	}
}

// Run repeats Step until the context ends.
func (w *Worker) Run(ctx context.Context) error {
	interval := w.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		w.Step(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
