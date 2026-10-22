package metering

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"cdn-go/agent/internal/spool"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/usageproto"
)

type testSource struct {
	rows       []usageproto.Row
	releases   int
	releaseErr bool
}

func (s *testSource) Minutes(_ context.Context, kind string) ([]int64, error) {
	if kind == "site" && len(s.rows) > 0 {
		return []int64{s.rows[0].Minute}, nil
	}
	return nil, nil
}
func (s *testSource) Snapshot(context.Context, string, int64) ([]usageproto.Row, uint64, error) {
	return s.rows, 7, nil
}
func (s *testSource) Release(context.Context, string, int64, uint64) error {
	s.releases++
	if s.releaseErr {
		return errors.New("TEST_ONLY_RELEASE_FAILED")
	}
	s.rows = nil
	return nil
}

type testReporter struct {
	calls  int
	lose   bool
	badAck bool
	rows   map[string]usageproto.Row
}

func (r *testReporter) Usage(_ context.Context, req *pb.UsageRequest) (*pb.UsageResponse, error) {
	r.calls++
	for _, p := range req.Minutes {
		row, e := usageproto.FromProto(p)
		if e != nil {
			return nil, e
		}
		r.rows[row.Key()] = row
	}
	if r.lose {
		r.lose = false
		return nil, errors.New("TEST_ONLY_ACK_LOST")
	}
	digest, e := usageproto.Digest(req)
	if r.badAck {
		digest = "TEST_ONLY_BAD_ACK"
	}
	return &pb.UsageResponse{Sha256: digest}, e
}
func fixture(t *testing.T) (*Worker, *testSource, *testReporter, *time.Time) {
	t.Helper()
	now := time.Now().UTC()
	minute := now.Truncate(time.Minute).Add(-time.Minute).Unix()
	source := &testSource{rows: []usageproto.Row{{ResourceType: "site", ResourceID: "9007199254740993", Minute: minute, Requests: 2, BodyBytesOut: 7, BytesOut: 90, Blocked: 1, Status2xx: 1, Status4xx: 1}}}
	store, e := spool.Open(filepath.Join(t.TempDir(), "private"), 1, "TEST_ONLY_INSTALLATION")
	if e != nil {
		t.Fatal(e)
	}
	reporter := &testReporter{rows: map[string]usageproto.Row{}}
	return &Worker{Source: source, Spool: store, Reporter: reporter, Now: func() time.Time { return now }}, source, reporter, &now
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestM306FsyncBeforeSharedReleaseAndPGConfirmation(t *testing.T) {
	w, s, r, _ := fixture(t)
	original := w.Spool.Write
	w.Spool.Write = func(string, []byte) error { return errors.New("TEST_ONLY_DISK_FULL") }
	if w.Once(t.Context()) == nil || s.releases != 0 || r.calls != 0 {
		t.Fatal("released or reported an undurable snapshot")
	}
	w.Spool.Write = original
	r.lose = true
	if w.Once(t.Context()) == nil {
		t.Fatal("lost acknowledgement treated as success")
	}
	batches, e := w.Spool.Load()
	must(t, e)
	if len(batches) != 1 || !batches[0].Released || len(batches[0].Rows) != 1 {
		t.Fatal("missing durable unacknowledged rows")
	}
	// A fresh store models a new Agent after the response was lost.
	reopened, e := spool.Open(w.Spool.Directory, 1, "TEST_ONLY_INSTALLATION")
	must(t, e)
	w.Spool = reopened
	must(t, w.Once(t.Context()))
	if len(r.rows) != 1 || r.calls != 2 {
		t.Fatal("retry changed logical totals")
	}
	batches, e = w.Spool.Load()
	must(t, e)
	if len(batches) != 0 {
		t.Fatal("confirmed local batch not released")
	}
}
func TestM306CrashAfterSharedPurgeBeforeLocalMarker(t *testing.T) {
	w, s, r, _ := fixture(t)
	write := w.Spool.Write
	writes := 0
	w.Spool.Write = func(path string, data []byte) error {
		writes++
		if writes == 2 {
			return errors.New("TEST_ONLY_CRASH_AFTER_PURGE")
		}
		return write(path, data)
	}
	if w.Once(t.Context()) == nil || s.releases != 1 || r.calls != 0 {
		t.Fatal("fault point not exercised")
	}
	w.Spool.Write = write
	must(t, w.Once(t.Context()))
	if s.releases != 2 || r.calls != 1 || len(r.rows) != 1 {
		t.Fatal("did not resume idempotent release")
	}
}
func TestM306_U044_ExpiryAtFixedMinuteEnd(t *testing.T) {
	w, s, r, now := fixture(t)
	minute := s.rows[0].Minute
	b, e := w.Spool.New("site", minute, 7, s.rows, *now)
	must(t, e)
	// First spool time and Agent restart do not move this deadline.
	*now = usageproto.ExpiresAt(minute)
	s.releaseErr = true
	alerts := 0
	w.Report = func(e error) {
		if strings.Contains(e.Error(), "USAGE_UNCONFIRMED_EXPIRED") {
			alerts++
		}
	}
	if w.Once(t.Context()) == nil {
		t.Fatal("release failure hidden")
	}
	raw, e := os.ReadFile(filepath.Join(w.Spool.Directory, b.Key()))
	must(t, e)
	if strings.Contains(string(raw), "resource_id") || !strings.Contains(string(raw), `"expired":true`) {
		t.Fatal("full expired billing rows retained")
	}
	if alerts != 1 || r.calls != 0 {
		t.Fatal("expiry failed to alert or still reported")
	}
	s.releaseErr = false
	must(t, w.Once(t.Context()))
	if alerts != 1 || r.calls != 0 {
		t.Fatal("repeated or replayed expired billing rows")
	}
	ledger, e := os.ReadFile(filepath.Join(w.Spool.Directory, "expired.jsonl"))
	must(t, e)
	if !strings.Contains(string(ledger), "USAGE_UNCONFIRMED_EXPIRED") || strings.Contains(string(ledger), "resource_id") {
		t.Fatal("invalid expiry summary")
	}
}
func TestM306BoundedChunksAndExactAcknowledgements(t *testing.T) {
	w, s, r, _ := fixture(t)
	base := s.rows[0]
	s.rows = nil
	for i := 1; i <= usageproto.MaxBatch+1; i++ {
		row := base
		row.ResourceID = strconv.Itoa(i)
		s.rows = append(s.rows, row)
	}
	r.badAck = true
	if w.Once(t.Context()) == nil {
		t.Fatal("wrong digest accepted")
	}
	r.badAck = false
	must(t, w.Once(t.Context()))
	if len(r.rows) != usageproto.MaxBatch+1 || r.calls != 3 {
		t.Fatal("chunk retry failed", r.calls, len(r.rows))
	}
}

// R-USE-01 / U-044: expired rows and the new minute reach durable local state
// before an unreachable master can exhaust the round's network budget.
type reportFunc func(context.Context, *pb.UsageRequest) (*pb.UsageResponse, error)

func (f reportFunc) Usage(ctx context.Context, req *pb.UsageRequest) (*pb.UsageResponse, error) {
	return f(ctx, req)
}
func TestM306LocalExpiryAndCollectionBeforeBlockedReplay(t *testing.T) {
	w, source, _, now := fixture(t)
	current := source.rows[0]
	older := current
	older.Minute -= 60
	old, e := w.Spool.New("site", older.Minute, 7, []usageproto.Row{older}, *now)
	must(t, e)
	old.Released = true
	must(t, w.Spool.Save(old))
	expired := current
	expired.Minute = now.Truncate(time.Minute).Add(-25 * time.Hour).Unix()
	b, e := w.Spool.New("site", expired.Minute, 7, []usageproto.Row{expired}, time.Unix(expired.Minute+60, 0))
	must(t, e)
	// The expired snapshot already owns its shared-memory handoff.
	b.Released = true
	must(t, w.Spool.Save(b))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	w.Reporter = reportFunc(func(context.Context, *pb.UsageRequest) (*pb.UsageResponse, error) {
		calls++
		if len(source.rows) != 0 {
			t.Fatal("network replay started before the new minute's durable handoff")
		}
		if _, e := os.Stat(filepath.Join(w.Spool.Directory, b.Key())); !os.IsNotExist(e) {
			t.Fatal("expired rows waited behind network replay", e)
		}
		if _, e := os.Stat(filepath.Join(w.Spool.Directory, "expired.jsonl")); e != nil {
			t.Fatal("expiry alarm not durable", e)
		}
		cancel()
		return nil, ctx.Err()
	})
	if !errors.Is(w.Once(ctx), context.Canceled) || calls != 1 {
		t.Fatal("cancelled replay continued", calls)
	}
	batches, e := w.Spool.Load()
	must(t, e)
	if len(batches) != 2 || !batches[0].Released || !batches[1].Released {
		t.Fatal("blocked replay lost the durable minutes")
	}
}
