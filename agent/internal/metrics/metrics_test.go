package metrics

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func TestM306MeasuredRatesAndResets(t *testing.T) {
	now := time.Now()
	boot := "00000000-0000-4000-8000-000000000001"
	raw := &pb.Metrics{NetworkReceivedBytes: 100, NetworkSentBytes: 200}
	fail := false
	s := &Sampler{Now: func() time.Time { return now }, BootID: func() (string, error) { return boot, nil }, Read: func(context.Context, string) (*pb.Metrics, error) {
		if fail {
			return nil, errors.New("TEST_ONLY_SAMPLE_FAILURE")
		}
		return raw, nil
	}}
	first, e := s.Collect(t.Context(), t.TempDir())
	if e != nil || !first.NetworkCounterReset || first.NetworkSentBps != nil {
		t.Fatal("first sample must not invent a rate", e)
	}
	now = now.Add(2 * time.Second)
	raw.NetworkReceivedBytes = 110
	raw.NetworkSentBytes = 220
	second, e := s.Collect(t.Context(), t.TempDir())
	if e != nil || second.GetNetworkReceivedBps() != 40 || second.GetNetworkSentBps() != 80 || second.NetworkIntervalMs != 2000 || second.NetworkCounterReset {
		t.Fatal("measured bytes to bits/second", second, e)
	}
	now = now.Add(time.Second)
	raw.NetworkSentBytes = 1
	third, e := s.Collect(t.Context(), t.TempDir())
	if e != nil || !third.NetworkCounterReset || third.NetworkSentBps != nil {
		t.Fatal("counter reset must omit rates", e)
	}
	now = now.Add(time.Second)
	boot = "00000000-0000-4000-8000-000000000002"
	fourth, e := s.Collect(t.Context(), t.TempDir())
	if e != nil || !fourth.NetworkCounterReset {
		t.Fatal("reboot not recognized", e)
	}
	now = now.Add(-time.Minute)
	back, e := s.Collect(t.Context(), t.TempDir())
	if e != nil || !back.NetworkCounterReset || back.NetworkSentBps != nil {
		t.Fatal("clock rollback produced a rate", e)
	}
	now = now.Add(2 * time.Second)
	fail = true
	if _, e = s.Collect(t.Context(), t.TempDir()); e == nil {
		t.Fatal("sampling failure swallowed")
	}
	fail = false
	boot = "TEST_ONLY_INVALID_BOOT"
	if _, e = s.Collect(t.Context(), t.TempDir()); e == nil {
		t.Fatal("invalid boot accepted")
	}
	boot = "00000000-0000-4000-8000-000000000002"
	now = now.Add(time.Millisecond)
	raw.NetworkSentBytes = math.MaxUint64
	if _, e = s.Collect(t.Context(), t.TempDir()); e == nil {
		t.Fatal("overflow rate accepted")
	}
}
