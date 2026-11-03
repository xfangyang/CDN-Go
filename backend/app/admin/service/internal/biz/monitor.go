package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/monitorproto"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const (
	MonitorConvergeTask   = "MONITOR_CONVERGE"
	MonitorNoticeTask     = "MONITOR_NOTICE"
	MonitorProjectionTask = "MONITOR_PROJECT"
)

func MonitorFailure(code string) *kerrors.Error {
	status := 400
	if slices.Contains([]string{"NOT_FOUND"}, code) {
		status = 404
	}
	if slices.Contains([]string{"REVISION_CONFLICT", "RESULT_CONFLICT", "TOKEN_CONFLICT", "GROUP_IN_USE", "DUPLICATE_SCOPE"}, code) {
		status = 409
	}
	if slices.Contains([]string{"AUTHENTICATION_FAILED", "NONCE_REPLAYED"}, code) {
		status = 401
	}
	if slices.Contains([]string{"UNAVAILABLE", "ES_UNCONFIGURED", "ARTIFACT_UNAVAILABLE", "BANDWIDTH_RECEIPT_INVALID"}, code) {
		status = 503
	}
	return kerrors.New(status, "MONITOR_"+code, "monitor operation: "+code)
}

type MonitorGroupSnapshot struct {
	ID           uint64   `json:"id"`
	Name         string   `json:"name"`
	Minimum      uint32   `json:"minimum"`
	FailureRatio float64  `json:"failure_ratio"`
	Points       []uint64 `json:"points"`
}
type MonitorRoundSnapshot struct {
	Assignment           *wire.Assignment       `json:"assignment"`
	Groups               []MonitorGroupSnapshot `json:"groups"`
	Points               []uint64               `json:"points"`
	ConsecutiveThreshold uint32                 `json:"consecutive_threshold"`
	Action               string                 `json:"action"`
}
type MonitorObservedResult struct {
	PointID    uint64
	ReceivedAt time.Time
	Result     *wire.ProbeResult
}
type MonitorJudgement struct {
	Ready  bool
	State  string
	Groups []*pb.MonitorGroupEvidence
}

// R-MON-01/02: names never determine validity; sixty seconds is inclusive.
func MonitorPointValid(enabled bool, heartbeat *time.Time, now time.Time) bool {
	return enabled && heartbeat != nil && !heartbeat.After(now) && now.Sub(*heartbeat) <= 60*time.Second
}
func MonitorSlot(now time.Time, interval uint32) (time.Time, time.Time) {
	if interval == 0 {
		return time.Time{}, time.Time{}
	}
	sec := int64(interval)
	start := time.Unix(now.Unix()/sec*sec, 0).UTC()
	return start, start.Add(time.Duration(interval) * time.Second)
}

// U-063: assigned results, not heartbeat-only points or missing reports, form the quorum/denominator.
func JudgeMonitorRound(snapshot MonitorRoundSnapshot, rows []MonitorObservedResult, valid map[uint64]bool, now time.Time) MonitorJudgement {
	out := MonitorJudgement{State: "WAITING"}
	if snapshot.Assignment == nil || snapshot.Assignment.Deadline == nil {
		return out
	}
	deadline := snapshot.Assignment.Deadline.AsTime()
	assigned := map[uint64]bool{}
	for _, id := range snapshot.Points {
		assigned[id] = true
	}
	seen := map[uint64]*wire.ProbeResult{}
	for _, r := range rows {
		if assigned[r.PointID] && r.Result != nil && r.ReceivedAt.Before(deadline) {
			seen[r.PointID] = r.Result
		}
	}
	if now.Before(deadline) && len(seen) < len(assigned) {
		return out
	}
	out.Ready = true
	out.State = "HEALTHY"
	insufficient := len(snapshot.Groups) == 0
	failed := false
	for _, g := range snapshot.Groups {
		e := &pb.MonitorGroupEvidence{GroupId: g.ID, Name: g.Name, MinimumValidPoints: g.Minimum, FailureRatio: g.FailureRatio}
		points := map[uint64]bool{}
		for _, id := range g.Points {
			if points[id] {
				continue
			}
			points[id] = true
			if valid[id] {
				e.ValidPoints++
				if r := seen[id]; r != nil {
					e.ReceivedResults++
					if !r.Success {
						e.FailedResults++
					}
				}
			}
		}
		if e.ReceivedResults < g.Minimum {
			insufficient = true
		} else if float64(e.FailedResults)/float64(e.ReceivedResults) >= g.FailureRatio {
			failed = true
		}
		out.Groups = append(out.Groups, e)
	}
	if insufficient {
		out.State = "INSUFFICIENT_POINTS"
	} else if failed {
		out.State = "JUDGED_FAILED"
	}
	return out
}

type MonitorCounters struct {
	Failures, Successes uint32
	Paused              bool
}

func monitorIncrement(v uint32) uint32 {
	if v < math.MaxUint32 {
		return v + 1
	}
	return v
}

// R-MON-03: insufficient evidence freezes both directions and every existing reason.
func AdvanceMonitorCounters(old MonitorCounters, state, action string, threshold uint32) MonitorCounters {
	if threshold == 0 || state == "INSUFFICIENT_POINTS" || state == "WAITING" {
		return old
	}
	switch state {
	case "JUDGED_FAILED":
		old.Failures = monitorIncrement(old.Failures)
		old.Successes = 0
		if old.Failures >= threshold && action == "PAUSE" {
			old.Paused = true
		}
	case "HEALTHY":
		old.Successes = monitorIncrement(old.Successes)
		old.Failures = 0
		if old.Successes >= threshold {
			old.Paused = false
		}
	}
	return old
}

type MonitorBandwidthSample struct {
	BootID     string
	SampledAt  time.Time
	TX         float64
	IntervalMS uint64
	Reset      bool
}
type MonitorBandwidthCounters struct {
	Exceeded, Recovered uint32
	Paused              bool
	BootID              string
	SampledAt           time.Time
	Digest              string
}

func (s MonitorBandwidthSample) Digest() string {
	raw, err := json.Marshal(s)
	if err != nil {
		panic(fmt.Errorf("marshal validated monitor sample: %w", err))
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// R-MON-04/U-063: this node-wide counter only consumes a new actual TX sample with full group readiness.
func AdvanceMonitorBandwidth(old MonitorBandwidthCounters, s MonitorBandwidthSample, now time.Time, limit uint64, threshold uint32, groupsReady bool) (MonitorBandwidthCounters, string) {
	if limit == 0 {
		old.Exceeded = 0
		old.Recovered = 0
		old.Paused = false
		return old, "DISABLED"
	}
	if threshold == 0 {
		return old, "UNCONFIGURED"
	}
	if s.BootID == "" || s.SampledAt.IsZero() || s.SampledAt.After(now) || s.IntervalMS == 0 || s.Reset || math.IsNaN(s.TX) || math.IsInf(s.TX, 0) || s.TX < 0 {
		return old, "INVALID_SAMPLE"
	}
	digest := s.Digest()
	if !old.SampledAt.IsZero() && !s.SampledAt.After(old.SampledAt) {
		if s.SampledAt.Equal(old.SampledAt) && s.BootID == old.BootID && digest == old.Digest {
			return old, "DUPLICATE"
		}
		if s.SampledAt.Equal(old.SampledAt) && s.BootID == old.BootID {
			return old, "CONFLICT"
		}
		return old, "LATE"
	}
	// Remember an observed sample even when the evidence gate is insufficient; it must not be replayed as a new sample later.
	old.BootID = s.BootID
	old.SampledAt = s.SampledAt
	old.Digest = digest
	if !groupsReady {
		return old, "INSUFFICIENT_POINTS"
	}
	if s.TX > float64(limit) {
		old.Exceeded = monitorIncrement(old.Exceeded)
		old.Recovered = 0
		if old.Exceeded >= threshold {
			old.Paused = true
		}
		return old, "EXCEEDED"
	}
	old.Recovered = monitorIncrement(old.Recovered)
	old.Exceeded = 0
	if old.Recovered >= threshold {
		old.Paused = false
	}
	return old, "RECOVERED"
}
func ValidateMonitorPoint(p *pb.MonitorPoint) error {
	if p == nil || p.Name == nil || strings.TrimSpace(p.GetName()) == "" || len(p.GetName()) > 128 || p.Enabled == nil {
		return MonitorFailure("INVALID_POINT")
	}
	if monitorproto.ValidateRuntime(&wire.RuntimeParameters{HeartbeatIntervalSeconds: p.GetHeartbeatIntervalSeconds(), PollIntervalSeconds: p.GetPollIntervalSeconds(), RequestTimeoutMs: p.GetRequestTimeoutMs(), Concurrency: p.GetConcurrency()}) != nil {
		return MonitorFailure("INVALID_RUNTIME")
	}
	return ValidateMonitorIDs(p.GroupIds)
}
func ValidateMonitorIDs(ids []uint64) error {
	seen := map[uint64]bool{}
	for _, id := range ids {
		if id == 0 || id > math.MaxInt64 || seen[id] {
			return MonitorFailure("INVALID_GROUPS")
		}
		seen[id] = true
	}
	return nil
}
func ValidateMonitorGroup(g *pb.MonitorGroup) error {
	if g == nil || g.Name == nil || strings.TrimSpace(g.GetName()) == "" || len(g.GetName()) > 128 || g.MinimumValidPoints == nil || g.GetMinimumValidPoints() < 1 || g.FailureRatio == nil || math.IsNaN(g.GetFailureRatio()) || g.GetFailureRatio() < 0 || g.GetFailureRatio() > 1 {
		return MonitorFailure("INVALID_GROUP")
	}
	return nil
}
func ValidateMonitorPolicy(p *pb.MonitorPolicy) error {
	if p == nil || strings.TrimSpace(p.GetName()) == "" || len(p.GetName()) > 128 || p.Enabled == nil || !slices.Contains([]string{"GLOBAL", "AREA", "NODE", "IP"}, p.GetScope()) || !slices.Contains([]string{"NONE", "PAUSE"}, p.GetAction()) || p.GetConsecutiveThreshold() == 0 || p.GetIntervalSeconds() == 0 || p.GetTimeoutMs() == 0 || p.GetTimeoutMs() > 300000 || uint64(p.GetTimeoutMs()) >= uint64(p.GetIntervalSeconds())*1000 {
		return MonitorFailure("INVALID_POLICY")
	}
	switch p.GetScope() {
	case "GLOBAL":
		if p.GetAreaId() != 0 || p.GetNodeId() != 0 || p.GetNodeIpId() != 0 {
			return MonitorFailure("INVALID_SCOPE")
		}
	case "AREA":
		if p.GetAreaId() == 0 || p.GetNodeId() != 0 || p.GetNodeIpId() != 0 {
			return MonitorFailure("INVALID_SCOPE")
		}
	case "NODE":
		if p.GetNodeId() == 0 || p.GetAreaId() != 0 || p.GetNodeIpId() != 0 {
			return MonitorFailure("INVALID_SCOPE")
		}
	case "IP":
		if p.GetNodeId() == 0 || p.GetAreaId() != 0 {
			return MonitorFailure("INVALID_SCOPE")
		}
	}
	if !slices.Contains([]string{"HTTP", "HTTPS", "TCP", "PING"}, p.GetProtocol()) {
		return MonitorFailure("INVALID_PROBE")
	}
	if p.GetProtocol() == "PING" {
		if p.GetPort() != 0 {
			return MonitorFailure("INVALID_PROBE")
		}
	} else if p.GetPort() < 1 || p.GetPort() > 65535 {
		return MonitorFailure("INVALID_PROBE")
	}
	if p.GetProtocol() == "HTTP" || p.GetProtocol() == "HTTPS" {
		u, e := url.ParseRequestURI(p.GetPath())
		if e != nil || u.IsAbs() || !strings.HasPrefix(p.GetPath(), "/") || strings.HasPrefix(p.GetPath(), "//") || strings.ContainsAny(p.GetPath(), "\r\n#") || p.GetExpectedStatus() < 100 || p.GetExpectedStatus() > 599 || strings.ContainsAny(p.GetHost(), "/\\\r\n@?# ") {
			return MonitorFailure("INVALID_PROBE")
		}
	} else if p.GetPath() != "" || p.GetHost() != "" || p.GetExpectedStatus() != 0 {
		return MonitorFailure("INVALID_PROBE")
	}
	return ValidateMonitorIDs(p.GroupIds)
}

// MonitorRuntime is deliberately separate from Agent identities and portal callers.
type MonitorRuntime interface {
	Register(context.Context, *wire.RegisterRequest) (*wire.RegisterResponse, error)
	Credential(context.Context, uint64) ([]byte, error)
	Heartbeat(context.Context, uint64, *wire.HeartbeatRequest) (*wire.HeartbeatResponse, error)
	Targets(context.Context, uint64) (*wire.TargetsResponse, error)
	Results(context.Context, uint64, *wire.ResultsRequest) (*wire.ResultsResponse, error)
}
