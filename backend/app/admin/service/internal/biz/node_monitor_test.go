package biz

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func monitorJSON(t *testing.T, id string, revision int64, stamp time.Time, fields map[string]any) json.RawMessage {
	t.Helper()
	fields["document_id"] = id
	fields["revision"] = revision
	fields["node_id"] = "7"
	fields["@timestamp"] = stamp.Format(time.RFC3339Nano)
	raw, e := json.Marshal(fields)
	require.NoError(t, e)
	return raw
}
func TestM311U051LatestResourcesSeparateFromBusinessMinutes(t *testing.T) {
	t0 := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	end := t0.Add(5 * time.Minute)
	host := []json.RawMessage{
		monitorJSON(t, "a", 1, t0, map[string]any{"cpu_percent": 95, "load_one": 9, "connections": 90, "network_sent_bps": 900}),
		monitorJSON(t, "a", 2, t0, map[string]any{"cpu_percent": 85, "load_one": 8, "connections": 80, "network_sent_bps": 800}),
		monitorJSON(t, "b", 1, t0.Add(time.Minute), map[string]any{"cpu_percent": 20, "load_one": 2, "connections": 10, "network_sent_bps": 100}),
		monitorJSON(t, "c", 1, t0.Add(2*time.Minute), map[string]any{"cpu_percent": 15, "load_one": 1, "connections": 5, "network_counter_reset": true, "network_sent_bps": 99999}),
	}
	samples, peak, e := AggregateNodeResources(host, "7", t0, end)
	require.NoError(t, e)
	require.Len(t, samples, 3)
	require.Equal(t, 800.0, *peak)
	latest := samples[2]
	require.Equal(t, 15.0, *latest.CpuPercent)
	require.Equal(t, 1.0, *latest.LoadOne)
	require.Equal(t, uint64(5), *latest.Connections)
	require.Nil(t, latest.NetworkSentBps)
	// R-STAT-03/09: merge resources in a minute BEFORE computing peak; ignore billing bytes.
	traffic := []json.RawMessage{
		monitorJSON(t, "site-a", 1, t0, map[string]any{"resource_type": "site", "bytes_out": 600, "body_bytes_out": 1}),
		monitorJSON(t, "site-a", 2, t0, map[string]any{"resource_type": "site", "bytes_out": 1200, "body_bytes_out": 1}),
		monitorJSON(t, "stream-b", 1, t0, map[string]any{"resource_type": "stream", "bytes_out": 1800}),
		monitorJSON(t, "site-c", 1, t0.Add(time.Minute), map[string]any{"resource_type": "site", "bytes_out": 600}),
	}
	minutes, total, businessPeak, e := AggregateNodeTraffic(traffic, "7", t0, end)
	require.NoError(t, e)
	require.Len(t, minutes, 2)
	require.Equal(t, uint64(3600), *total)
	require.Equal(t, 400.0, *businessPeak)
	require.Equal(t, uint64(3000), minutes[0].BytesOut)
	require.NotEqual(t, *peak, *businessPeak)
	empty, p, e := AggregateNodeResources(nil, "7", t0, end)
	require.NoError(t, e)
	require.Empty(t, empty)
	require.Nil(t, p)
	emptyMinutes, bytes, rate, e := AggregateNodeTraffic(nil, "7", t0, end)
	require.NoError(t, e)
	require.Empty(t, emptyMinutes)
	require.Nil(t, bytes)
	require.Nil(t, rate)
}
func TestM311RSTAT07WindowValidationAndRefresh(t *testing.T) {
	now := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	for _, m := range []uint32{0, 5, 10, 30, 60} {
		a, b, e := MonitorWindow(now, m, nil, nil)
		require.NoError(t, e)
		require.True(t, a.Before(b))
		require.Equal(t, now, b)
	}
	_, b, e := MonitorWindow(now.Add(time.Minute), 5, nil, nil)
	require.NoError(t, e)
	require.Equal(t, now.Add(time.Minute), b)
	stamp := timestamppb.New(now)
	_, _, e = MonitorWindow(now, 0, stamp, stamp)
	require.NoError(t, e)
	for _, tc := range []struct {
		m    uint32
		a, b *timestamppb.Timestamp
	}{{1, nil, nil}, {5, stamp, stamp}, {0, stamp, nil}, {0, nil, stamp}, {0, stamp, timestamppb.New(now.Add(-time.Minute))}, {0, stamp, timestamppb.New(now.Add(7*24*time.Hour + time.Second))}, {0, &timestamppb.Timestamp{Nanos: -1}, stamp}} {
		_, _, e = MonitorWindow(now, tc.m, tc.a, tc.b)
		require.Error(t, e)
	}
}
func TestM311RejectCorruptOrCrossNodeSamples(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	end := now.Add(time.Hour)
	for _, raw := range []json.RawMessage{json.RawMessage(`{`), monitorJSON(t, "", 1, now, map[string]any{}), monitorJSON(t, "a", 0, now, map[string]any{}), monitorJSON(t, "a", 1, end, map[string]any{}), monitorJSON(t, "a", 1, now, map[string]any{"cpu_percent": 101}), monitorJSON(t, "a", 1, now, map[string]any{"load_one": -1})} {
		_, _, e := AggregateNodeResources([]json.RawMessage{raw}, "7", now, end)
		require.Error(t, e)
	}
	raw := monitorJSON(t, "a", 1, now, map[string]any{})
	_, _, e := AggregateNodeResources([]json.RawMessage{raw}, "8", now, end)
	require.Error(t, e)
	for _, fields := range []map[string]any{{"resource_type": "other", "bytes_out": 1}, {"resource_type": "site"}} {
		_, _, _, e := AggregateNodeTraffic([]json.RawMessage{monitorJSON(t, "a", 1, now, fields)}, "7", now, end)
		require.Error(t, e)
	}
}
