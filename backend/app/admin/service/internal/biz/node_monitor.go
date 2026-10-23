package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func MonitorError(reason string) *errors.Error {
	if reason == "ES_UNCONFIGURED" || reason == "ES_UNAVAILABLE" {
		return errors.ServiceUnavailable(reason, reason)
	}
	return errors.BadRequest("NODE_MONITOR_"+reason, reason)
}

// MonitorWindow recalculates shortcuts per request. / R-STAT-07。
func MonitorWindow(now time.Time, minutes uint32, start, end *timestamppb.Timestamp) (time.Time, time.Time, error) {
	if start != nil || end != nil {
		if minutes != 0 || start == nil || end == nil || start.CheckValid() != nil || end.CheckValid() != nil {
			return time.Time{}, time.Time{}, MonitorError("TIME_RANGE_INVALID")
		}
		a, b := start.AsTime(), end.AsTime()
		if a.After(b) || b.Sub(a) > 7*24*time.Hour {
			return time.Time{}, time.Time{}, MonitorError("TIME_RANGE_INVALID")
		}
		return a, b, nil
	}
	if minutes == 0 {
		minutes = 5
	}
	if minutes != 5 && minutes != 10 && minutes != 30 && minutes != 60 {
		return time.Time{}, time.Time{}, MonitorError("TIME_RANGE_INVALID")
	}
	return now.UTC().Add(-time.Duration(minutes) * time.Minute), now.UTC(), nil
}

type monitorDocument struct {
	ID           string    `json:"document_id"`
	Revision     int64     `json:"revision"`
	NodeID       string    `json:"node_id"`
	Timestamp    time.Time `json:"@timestamp"`
	CPU          *float64  `json:"cpu_percent"`
	Load         *float64  `json:"load_one"`
	Connections  *uint64   `json:"connections"`
	MemoryTotal  *uint64   `json:"memory_total_bytes"`
	MemoryUsed   *uint64   `json:"memory_used_bytes"`
	DiskTotal    *uint64   `json:"disk_total_bytes"`
	DiskUsed     *uint64   `json:"disk_used_bytes"`
	RX           *float64  `json:"network_received_bps"`
	TX           *float64  `json:"network_sent_bps"`
	Reset        bool      `json:"network_counter_reset"`
	BytesOut     *uint64   `json:"bytes_out"`
	ResourceType string    `json:"resource_type"`
}

// LatestMonitorDocuments also protects callers from duplicated pages/revisions. / §11.2。
func latestMonitorDocuments(raw []json.RawMessage, node string, start, end time.Time) ([]monitorDocument, error) {
	byID := map[string]monitorDocument{}
	for _, data := range raw {
		var d monitorDocument
		if json.Unmarshal(data, &d) != nil || d.ID == "" || d.Revision < 1 || d.NodeID != node || d.Timestamp.IsZero() || d.Timestamp.Before(start) || !d.Timestamp.Before(end) {
			return nil, MonitorError("DATA_INVALID")
		}
		if old, ok := byID[d.ID]; !ok || d.Revision > old.Revision {
			byID[d.ID] = d
		}
	}
	out := make([]monitorDocument, 0, len(byID))
	for _, d := range byID {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Timestamp.Equal(out[j].Timestamp) {
			return out[i].ID < out[j].ID
		}
		return out[i].Timestamp.Before(out[j].Timestamp)
	})
	return out, nil
}
func validMonitorNumber(n *float64) bool {
	return n == nil || (!math.IsNaN(*n) && !math.IsInf(*n, 0) && *n >= 0)
}

// AggregateNodeResources keeps CPU/load/connections latest and NIC TX peak. / U-051。
func AggregateNodeResources(raw []json.RawMessage, node string, start, end time.Time) ([]*pb.NodeMonitorSample, *float64, error) {
	docs, e := latestMonitorDocuments(raw, node, start, end)
	if e != nil {
		return nil, nil, e
	}
	samples := make([]*pb.NodeMonitorSample, 0, len(docs))
	var peak *float64
	for _, d := range docs {
		if !validMonitorNumber(d.CPU) || !validMonitorNumber(d.Load) || !validMonitorNumber(d.RX) || !validMonitorNumber(d.TX) || (d.CPU != nil && *d.CPU > 100) {
			return nil, nil, MonitorError("DATA_INVALID")
		}
		s := &pb.NodeMonitorSample{SampledAt: timestamppb.New(d.Timestamp), CpuPercent: d.CPU, LoadOne: d.Load, Connections: d.Connections, MemoryTotalBytes: d.MemoryTotal, MemoryUsedBytes: d.MemoryUsed, DiskTotalBytes: d.DiskTotal, DiskUsedBytes: d.DiskUsed, NetworkReceivedBps: d.RX, NetworkSentBps: d.TX, NetworkCounterReset: d.Reset}
		if d.Reset {
			s.NetworkReceivedBps = nil
			s.NetworkSentBps = nil
		}
		if s.NetworkSentBps != nil && (peak == nil || *s.NetworkSentBps > *peak) {
			n := *s.NetworkSentBps
			peak = &n
		}
		samples = append(samples, s)
	}
	return samples, peak, nil
}

// AggregateNodeTraffic merges resources within each minute before peak. / R-STAT-03/09, U-051。
func AggregateNodeTraffic(raw []json.RawMessage, node string, start, end time.Time) ([]*pb.NodeMonitorMinute, *uint64, *float64, error) {
	docs, e := latestMonitorDocuments(raw, node, start, end)
	if e != nil {
		return nil, nil, nil, e
	}
	minutes := map[int64]uint64{}
	for _, d := range docs {
		if d.BytesOut == nil || (d.ResourceType != "site" && d.ResourceType != "stream") || !d.Timestamp.Equal(d.Timestamp.Truncate(time.Minute)) {
			return nil, nil, nil, MonitorError("DATA_INVALID")
		}
		key := d.Timestamp.Unix()
		old := minutes[key]
		if math.MaxUint64-old < *d.BytesOut {
			return nil, nil, nil, MonitorError("TRAFFIC_OVERFLOW")
		}
		minutes[key] = old + *d.BytesOut
	}
	out := make([]*pb.NodeMonitorMinute, 0, len(minutes))
	var total uint64
	var peak float64
	for stamp, b := range minutes {
		if math.MaxUint64-total < b {
			return nil, nil, nil, MonitorError("TRAFFIC_OVERFLOW")
		}
		total += b
		rate := float64(b) * 8 / 60
		if rate > peak {
			peak = rate
		}
		out = append(out, &pb.NodeMonitorMinute{Minute: timestamppb.New(time.Unix(stamp, 0)), BytesOut: b, BandwidthBps: rate})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Minute.AsTime().Before(out[j].Minute.AsTime()) })
	if len(out) == 0 {
		return out, nil, nil, nil
	}
	return out, &total, &peak, nil
}
