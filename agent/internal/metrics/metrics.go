// Package metrics adds measured sampling intervals and reset-aware network rates.
package metrics

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"cdn-go/agent/internal/heartbeat"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type Sampler struct {
	Read         func(context.Context, string) (*pb.Metrics, error)
	BootID       func() (string, error)
	Now          func() time.Time
	mu           sync.Mutex
	previous     *pb.Metrics
	previousTime time.Time
	boot         string
}

func New() *Sampler {
	return &Sampler{Read: heartbeat.Collect, Now: time.Now, BootID: func() (string, error) {
		b, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
		return strings.TrimSpace(string(b)), e
	}}
}
func (s *Sampler) Collect(ctx context.Context, path string) (*pb.Metrics, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, e := s.Read(ctx, path)
	if e != nil {
		return nil, e
	}
	if m == nil {
		return nil, fmt.Errorf("AGENT_METRICS_MISSING")
	}
	boot, e := s.BootID()
	if e != nil {
		return nil, e
	}
	id, e := uuid.Parse(boot)
	if e != nil || id == uuid.Nil || id.String() != boot {
		return nil, fmt.Errorf("AGENT_BOOT_ID_INVALID")
	}
	now := s.Now()
	m = proto.Clone(m).(*pb.Metrics)
	m.SampledAt = timestamppb.New(now.UTC())
	m.BootId = boot
	m.NetworkReceivedBps = nil
	m.NetworkSentBps = nil
	m.NetworkIntervalMs = 0
	m.NetworkCounterReset = true
	if s.previous != nil && s.boot == boot && now.After(s.previousTime) && m.NetworkReceivedBytes >= s.previous.NetworkReceivedBytes && m.NetworkSentBytes >= s.previous.NetworkSentBytes {
		elapsed := now.Sub(s.previousTime)
		if elapsed < time.Millisecond {
			return nil, fmt.Errorf("AGENT_NETWORK_INTERVAL_INVALID")
		}
		rx := float64(m.NetworkReceivedBytes-s.previous.NetworkReceivedBytes) * 8 / elapsed.Seconds()
		tx := float64(m.NetworkSentBytes-s.previous.NetworkSentBytes) * 8 / elapsed.Seconds()
		if math.IsInf(rx, 0) || math.IsInf(tx, 0) || rx > math.MaxInt64 || tx > math.MaxInt64 {
			return nil, fmt.Errorf("AGENT_NETWORK_RATE_OVERFLOW")
		}
		m.NetworkReceivedBps = &rx
		m.NetworkSentBps = &tx
		m.NetworkIntervalMs = uint64(elapsed.Milliseconds())
		m.NetworkCounterReset = false
	}
	s.previous = proto.Clone(m).(*pb.Metrics)
	s.previousTime = now
	s.boot = boot
	return m, nil
}
