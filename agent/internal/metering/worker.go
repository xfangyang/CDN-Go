package metering

import (
	"context"
	"fmt"
	"time"

	"cdn-go/agent/internal/spool"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/usageproto"
)

type Reporter interface {
	Usage(context.Context, *pb.UsageRequest) (*pb.UsageResponse, error)
}
type Worker struct {
	Source   Source
	Spool    *spool.Store
	Reporter Reporter
	Now      func() time.Time
	Report   func(error)
	Enabled  func() bool
}

func (w *Worker) report(e error) {
	if e != nil && w.Report != nil {
		w.Report(e)
	}
}
func (w *Worker) Run(ctx context.Context) error {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if w.Enabled == nil || w.Enabled() {
			w.report(w.Once(ctx))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// Once persists the complete snapshot before releasing any shared-memory key.
// A crash at any later point resumes the same rows and acknowledgement cursor.
func (w *Worker) Once(ctx context.Context) error {
	// A failed endpoint must not consume the next collection/expiry round.
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	keys, e := w.Spool.Keys()
	if e != nil {
		return e
	}
	existing := map[string]bool{}
	failed := map[string]bool{}
	var first error
	// Finish local handoff and expiry before attempting any network report.
	// Read one minute at a time, even after a day-long outage.
	for _, key := range keys {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		existing[key] = true
		b, err := w.Spool.Read(key)
		if err == nil {
			err = w.handoff(ctx, b)
		}
		if err != nil {
			failed[key] = true
			if first == nil {
				first = err
			}
		}
	}
	for _, kind := range []string{"site", "stream"} {
		minutes, e := w.Source.Minutes(ctx, kind)
		if e != nil {
			if first == nil {
				first = e
			}
			continue
		}
		for _, minute := range minutes {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			key := (&spool.Batch{Kind: kind, Minute: minute}).Key()
			if existing[key] {
				continue
			}
			rows, revision, e := w.Source.Snapshot(ctx, kind, minute)
			if e != nil {
				if old, ok := w.Source.(interface {
					ExpirySummary(context.Context, string, int64) (spool.Summary, uint64, error)
				}); ok && usageproto.Expired(minute, w.Now()) {
					summary, revision, summaryErr := old.ExpirySummary(ctx, kind, minute)
					if summaryErr == nil {
						b, saveErr := w.Spool.NewExpiry(kind, minute, revision, summary, w.Now())
						if saveErr == nil {
							saveErr = w.process(ctx, b)
						}
						e = saveErr
					} else {
						e = summaryErr
					}
				}
				if e != nil && first == nil {
					first = e
				}
				continue
			}
			b, e := w.Spool.New(kind, minute, revision, rows, w.Now())
			if e == nil {
				e = w.handoff(ctx, b)
			}
			if e != nil {
				failed[key] = true
				if first == nil {
					first = e
				}
			}
		}
	}
	keys, e = w.Spool.Keys()
	if e != nil {
		return e
	}
	for _, key := range keys {
		if failed[key] {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b, err := w.Spool.Read(key)
		if err == nil {
			err = w.process(ctx, b)
		}
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}
func (w *Worker) handoff(ctx context.Context, b *spool.Batch) error {
	if b.Expired || usageproto.Expired(b.Minute, w.Now()) {
		return w.process(ctx, b)
	}
	if b.Released {
		return nil
	}
	if e := w.Source.Release(ctx, b.Kind, b.Minute, b.Revision); e != nil {
		return e
	}
	b.Released = true
	return w.Spool.Save(b)
}
func (w *Worker) process(ctx context.Context, b *spool.Batch) error {
	if b.Expired || usageproto.Expired(b.Minute, w.Now()) {
		if e := w.Spool.Expire(b); e != nil {
			return e
		}
		if !b.Alerted && b.Summary.Rows > 0 {
			if e := w.Spool.ArchiveExpiry(b); e != nil {
				return e
			}
			w.report(fmt.Errorf("USAGE_UNCONFIRMED_EXPIRED node=%d kind=%s minute=%d rows=%d body_bytes_out=%s bytes_out=%s; acknowledgement unknown", b.NodeID, b.Kind, b.Minute, b.Summary.Rows, b.Summary.BodyBytesOut, b.Summary.BytesOut))
			b.Alerted = true
			if e := w.Spool.Save(b); e != nil {
				return e
			}
		}
		if !b.Released {
			if e := w.Source.Release(ctx, b.Kind, b.Minute, b.Revision); e != nil {
				return e
			}
			b.Released = true
			if e := w.Spool.Save(b); e != nil {
				return e
			}
		}
		return w.Spool.Remove(b)
	}
	if !b.Released {
		if e := w.Source.Release(ctx, b.Kind, b.Minute, b.Revision); e != nil {
			return e
		}
		b.Released = true
		if e := w.Spool.Save(b); e != nil {
			return e
		}
	}
	for b.Cursor < len(b.Rows) {
		if usageproto.Expired(b.Minute, w.Now()) {
			return w.process(ctx, b)
		}
		end := min(b.Cursor+usageproto.MaxBatch, len(b.Rows))
		req := usageproto.Request(b.Rows[b.Cursor:end])
		digest, e := usageproto.Digest(req)
		if e != nil {
			return e
		}
		sendCtx, cancel := context.WithDeadline(ctx, minTime(w.Now().Add(10*time.Second), usageproto.ExpiresAt(b.Minute)))
		response, e := w.Reporter.Usage(sendCtx, req)
		cancel()
		if e != nil {
			return e
		}
		if response == nil || response.Sha256 != digest {
			return fmt.Errorf("USAGE_ACK_MISMATCH")
		}
		b.Cursor = end
		if e = w.Spool.Save(b); e != nil {
			return e
		}
	}
	return w.Spool.Remove(b)
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
