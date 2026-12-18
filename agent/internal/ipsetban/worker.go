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

// Sink takes the bans to the master (`POST /agent/v1/events`). / M7-07
type Sink interface {
	Send(ctx context.Context, bans []Event) error
}

// Reporting limits: a batch goes out when it holds MaxBatch bans or when the oldest has waited
// FlushAfter; if the master cannot be reached the newest MaxPending are kept.
const (
	MaxBatch   = 500
	MaxPending = 5000
	FlushAfter = 5 * time.Second
)

// Worker takes every ban the node queued, reports them to the master and, when the kernel is in
// use, moves the ones marked for it into the kernel set; it also keeps the global blacklist in
// step with the applied firewall settings.
type Worker struct {
	Events Events
	// Sets is nil on a host that cannot use kernel sets: bans are still reported.
	Sets Sets
	// Sink is where bans are reported; nil reports nothing.
	Sink Sink
	// Firewall returns the applied settings, false when the master configured none.
	Firewall func() (firewallsetting.CC, bool)
	// Enabled says whether the node has an applied configuration; bans are only drained then.
	Enabled  func() bool
	Interval time.Duration
	Report   func(error)
	Now      func() time.Time

	ready     bool
	blacklist []string
	synced    bool
	pending   []Event
	oldest    time.Time
	lastError string
	failed    bool
}

func (w *Worker) report(err error) {
	if err == nil || w.Report == nil {
		return
	}
	w.failed = true
	// The same failure every few seconds is told once.
	if text := err.Error(); text != w.lastError {
		w.lastError = text
		w.Report(err)
	}
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Step runs one round: it prepares the sets once, replaces the blacklist when the settings
// changed, installs the queued kernel bans and reports every queued ban.
func (w *Worker) Step(ctx context.Context) {
	if w.Enabled != nil && !w.Enabled() {
		return
	}
	w.failed = false
	defer func() {
		if !w.failed {
			w.lastError = ""
		}
	}()
	cc, configured := w.Firewall()
	wanted := w.Sets != nil && configured && cc.Enabled && cc.NeedsIPSet()
	if w.Sets != nil && (wanted || w.synced) {
		w.syncKernel(ctx, cc, wanted)
	}
	events, err := w.Events.DrainBans(ctx, MaxBatch)
	if err != nil {
		w.report(err)
	} else {
		w.kernel(ctx, events, wanted)
		w.queue(events)
	}
	w.flush(ctx)
}

func (w *Worker) syncKernel(ctx context.Context, cc firewallsetting.CC, wanted bool) {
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
}

// kernel installs the bans the node marked for the kernel set.
func (w *Worker) kernel(ctx context.Context, events []Event, wanted bool) {
	if !wanted || !w.ready {
		return
	}
	bans := make([]Ban, 0, len(events))
	for _, event := range events {
		if event.Kernel {
			bans = append(bans, Ban{Network: event.Network, Seconds: event.Seconds})
		}
	}
	if len(bans) > 0 {
		w.report(w.Sets.AddBans(ctx, bans))
	}
}

func (w *Worker) queue(events []Event) {
	if w.Sink == nil || len(events) == 0 {
		return
	}
	if len(w.pending) == 0 {
		w.oldest = w.now()
	}
	w.pending = append(w.pending, events...)
	if extra := len(w.pending) - MaxPending; extra > 0 {
		w.pending = slices.Clone(w.pending[extra:])
	}
}

// flush sends the pending bans once a batch is full or the oldest has waited long enough.
func (w *Worker) flush(ctx context.Context) {
	for w.Sink != nil && len(w.pending) > 0 && (len(w.pending) >= MaxBatch || w.now().Sub(w.oldest) >= FlushAfter) {
		n := min(len(w.pending), MaxBatch)
		if err := w.Sink.Send(ctx, w.pending[:n]); err != nil {
			w.report(err)
			return
		}
		w.pending = slices.Clone(w.pending[n:])
		w.oldest = w.now()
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
