package biz

import (
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"testing"
	"time"
)

func TestM405RMON02HeartbeatBoundary(t *testing.T) {
	now := time.Unix(2000000000, 0)
	at := now.Add(-60 * time.Second)
	require.True(t, MonitorPointValid(true, &at, now))
	require.False(t, MonitorPointValid(false, &at, now))
	at = at.Add(-time.Nanosecond)
	require.False(t, MonitorPointValid(true, &at, now))
	require.False(t, MonitorPointValid(true, nil, now))
}
func TestM405U063UTCSlot(t *testing.T) {
	now := time.Unix(121, 500).UTC()
	start, end := MonitorSlot(now, 60)
	require.Equal(t, int64(120), start.Unix())
	require.Equal(t, int64(180), end.Unix())
}
func TestM405RMON01To03EffectiveResultsQuorum(t *testing.T) {
	now := time.Unix(2000000000, 0)
	deadline := now.Add(time.Minute)
	snap := MonitorRoundSnapshot{Assignment: &wire.Assignment{Deadline: timestamppb.New(deadline)}, Points: []uint64{1, 2, 3}, Groups: []MonitorGroupSnapshot{{ID: 1, Name: "custom-any-name", Minimum: 3, FailureRatio: 0.5, Points: []uint64{1, 2, 3}}}}
	results := []MonitorObservedResult{{PointID: 1, ReceivedAt: now, Result: &wire.ProbeResult{Success: false}}}
	valid := map[uint64]bool{1: true, 2: true, 3: true}
	require.False(t, JudgeMonitorRound(snap, results, valid, now).Ready)
	require.Equal(t, "INSUFFICIENT_POINTS", JudgeMonitorRound(snap, results, valid, deadline).State)
	results = append(results, MonitorObservedResult{PointID: 2, ReceivedAt: now, Result: &wire.ProbeResult{Success: false}}, MonitorObservedResult{PointID: 3, ReceivedAt: now, Result: &wire.ProbeResult{Success: true}})
	judged := JudgeMonitorRound(snap, results, valid, now)
	require.True(t, judged.Ready)
	require.Equal(t, "JUDGED_FAILED", judged.State)
	require.Equal(t, uint32(3), judged.Groups[0].ReceivedResults)
	valid[2] = false
	require.Equal(t, "INSUFFICIENT_POINTS", JudgeMonitorRound(snap, results, valid, deadline).State)
	valid[2] = true
	results[1].ReceivedAt = deadline
	require.Equal(t, "INSUFFICIENT_POINTS", JudgeMonitorRound(snap, results, valid, deadline).State)
}
func TestM405RMON02EveryGroupMustHaveQuorum(t *testing.T) {
	now := time.Now().UTC()
	s := MonitorRoundSnapshot{Assignment: &wire.Assignment{Deadline: timestamppb.New(now)}, Points: []uint64{1, 2}, Groups: []MonitorGroupSnapshot{{ID: 1, Minimum: 1, FailureRatio: 1, Points: []uint64{1}}, {ID: 2, Minimum: 2, FailureRatio: 1, Points: []uint64{2}}}}
	r := []MonitorObservedResult{{PointID: 1, ReceivedAt: now.Add(-time.Second), Result: &wire.ProbeResult{}}, {PointID: 2, ReceivedAt: now.Add(-time.Second), Result: &wire.ProbeResult{}}}
	require.Equal(t, "INSUFFICIENT_POINTS", JudgeMonitorRound(s, r, map[uint64]bool{1: true, 2: true}, now).State)
}
func TestM405RMON03CountersFreezeAndBothDirections(t *testing.T) {
	s := MonitorCounters{}
	for range 2 {
		s = AdvanceMonitorCounters(s, "JUDGED_FAILED", "PAUSE", 3)
	}
	require.False(t, s.Paused)
	same := AdvanceMonitorCounters(s, "INSUFFICIENT_POINTS", "PAUSE", 3)
	require.Equal(t, s, same)
	s = AdvanceMonitorCounters(s, "JUDGED_FAILED", "PAUSE", 3)
	require.True(t, s.Paused)
	for range 2 {
		s = AdvanceMonitorCounters(s, "HEALTHY", "PAUSE", 3)
	}
	require.True(t, s.Paused)
	s = AdvanceMonitorCounters(s, "HEALTHY", "PAUSE", 3)
	require.False(t, s.Paused)
	require.False(t, AdvanceMonitorCounters(MonitorCounters{}, "JUDGED_FAILED", "NONE", 1).Paused)
}
func TestM405RMON04ActualSamplesSharedThresholdAndFreeze(t *testing.T) {
	now := time.Unix(2000000000, 0)
	s := MonitorBandwidthCounters{}
	sample := MonitorBandwidthSample{BootID: "boot-test", SampledAt: now.Add(-time.Second), TX: 101, IntervalMS: 15000}
	var state string
	s, state = AdvanceMonitorBandwidth(s, sample, now, 100, 2, true)
	require.Equal(t, "EXCEEDED", state)
	require.False(t, s.Paused)
	same, state := AdvanceMonitorBandwidth(s, sample, now, 100, 2, true)
	require.Equal(t, "DUPLICATE", state)
	require.Equal(t, s, same)
	sample.TX = 102
	_, state = AdvanceMonitorBandwidth(s, sample, now, 100, 2, true)
	require.Equal(t, "CONFLICT", state)
	sample.SampledAt = now
	sample.TX = 101
	s, state = AdvanceMonitorBandwidth(s, sample, now, 100, 2, false)
	require.Equal(t, "INSUFFICIENT_POINTS", state)
	require.Equal(t, uint32(1), s.Exceeded)
	sample.SampledAt = now.Add(time.Second)
	s, state = AdvanceMonitorBandwidth(s, sample, now.Add(time.Second), 100, 2, true)
	require.Equal(t, "EXCEEDED", state)
	require.True(t, s.Paused)
	sample.SampledAt = now.Add(2 * time.Second)
	sample.TX = 100
	s, _ = AdvanceMonitorBandwidth(s, sample, now.Add(2*time.Second), 100, 2, true)
	require.True(t, s.Paused)
	sample.SampledAt = now.Add(3 * time.Second)
	s, _ = AdvanceMonitorBandwidth(s, sample, now.Add(3*time.Second), 100, 2, true)
	require.False(t, s.Paused)
	s.Paused = true
	sample.Reset = true
	old := s
	s, state = AdvanceMonitorBandwidth(s, sample, now.Add(4*time.Second), 100, 2, true)
	require.Equal(t, "INVALID_SAMPLE", state)
	require.Equal(t, old, s)
	s, state = AdvanceMonitorBandwidth(s, sample, now, 0, 2, false)
	require.Equal(t, "DISABLED", state)
	require.False(t, s.Paused)
}
