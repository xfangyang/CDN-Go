package task

import (
	"context"
	"errors"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
)

type fakeWafSweeper struct {
	err   error
	calls int
}

func (f *fakeWafSweeper) SweepSubscriptions(context.Context) error { f.calls++; return f.err }

// §9.14: the minute sweep fetches due subscriptions; a read-only license is not a failure, a real error is.
func TestM709WafSyncTask(t *testing.T) {
	sweeper := &fakeWafSweeper{}
	run := NewWafSyncTask(sweeper)
	if err := run(context.Background(), WafSyncType, &struct{}{}); err != nil || sweeper.calls != 1 {
		t.Fatalf("a sweep runs once: %v %d", err, sweeper.calls)
	}
	sweeper.err = biz.LicenseDenied()
	if err := run(context.Background(), WafSyncType, &struct{}{}); err != nil {
		t.Fatalf("a read-only license waits for the next minute: %v", err)
	}
	sweeper.err = errors.New("database down")
	if err := run(context.Background(), WafSyncType, &struct{}{}); err == nil {
		t.Fatal("a real error is reported")
	}
}
