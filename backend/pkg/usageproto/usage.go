// Package usageproto defines the final-minute handoff shared by Lua, Agent and master.
package usageproto

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	MaxCounter uint64 = 1<<53 - 1 // U-043: exact Lua integers.
	MaxBatch          = 128
	Retention         = 24 * time.Hour
)

// Row is also the private local snapshot format; no credentials or request material.
type Row struct {
	ResourceType    string `json:"resource_type"`
	ResourceID      string `json:"resource_id"`
	Minute          int64  `json:"minute"`
	Requests        uint64 `json:"requests"`
	BodyBytesOut    uint64 `json:"body_bytes_out"`
	BytesOut        uint64 `json:"bytes_out"`
	BytesIn         uint64 `json:"bytes_in"`
	OriginBytes     uint64 `json:"origin_bytes"`
	CacheHits       uint64 `json:"cache_hits"`
	Status2xx       uint64 `json:"status_2xx"`
	Status3xx       uint64 `json:"status_3xx"`
	Status4xx       uint64 `json:"status_4xx"`
	Status5xx       uint64 `json:"status_5xx"`
	Blocked         uint64 `json:"blocked"`
	PeakConnections uint64 `json:"peak_connections"`
}

// ExpiresAt / Expired are the single U-044 policy; retries never move this deadline.
func ExpiresAt(minute int64) time.Time {
	return time.Unix(minute, 0).UTC().Add(time.Minute + Retention)
}
func Expired(minute int64, now time.Time) bool { return !now.Before(ExpiresAt(minute)) }
func ValidMinute(minute int64, now time.Time) bool {
	return minute > 0 && minute%60 == 0 && minute <= now.Unix()-60
}
func (r Row) Validate(now time.Time) error {
	id, err := agentproto.ParseID(r.ResourceID)
	if err != nil || id > math.MaxInt64 || (r.ResourceType != "site" && r.ResourceType != "stream") || !ValidMinute(r.Minute, now) {
		return fmt.Errorf("USAGE_INVALID_ROW")
	}
	for _, n := range []uint64{r.Requests, r.BodyBytesOut, r.BytesOut, r.BytesIn, r.OriginBytes, r.CacheHits, r.Status2xx, r.Status3xx, r.Status4xx, r.Status5xx, r.Blocked, r.PeakConnections} {
		if n > MaxCounter {
			return fmt.Errorf("USAGE_COUNTER_OVERFLOW")
		}
	}
	if r.BodyBytesOut > r.BytesOut || r.CacheHits > r.Requests || r.Blocked > r.Requests || r.Status2xx+r.Status3xx+r.Status4xx+r.Status5xx > r.Requests {
		return fmt.Errorf("USAGE_INCONSISTENT_ROW")
	}
	if r.ResourceType == "stream" && r.CacheHits+r.Status2xx+r.Status3xx+r.Status4xx+r.Status5xx != 0 {
		return fmt.Errorf("USAGE_STREAM_HTTP_FIELDS")
	}
	return nil
}
func (r Row) Proto() *pb.UsageMinute {
	id, _ := strconv.ParseUint(r.ResourceID, 10, 63)
	return &pb.UsageMinute{ResourceType: r.ResourceType, ResourceId: id, Minute: timestamppb.New(time.Unix(r.Minute, 0).UTC()), Requests: r.Requests, BodyBytesOut: r.BodyBytesOut, BytesOut: r.BytesOut, BytesIn: r.BytesIn, OriginBytes: r.OriginBytes, CacheHits: r.CacheHits, Status_2Xx: r.Status2xx, Status_3Xx: r.Status3xx, Status_4Xx: r.Status4xx, Status_5Xx: r.Status5xx, Blocked: r.Blocked, PeakConnections: r.PeakConnections}
}
func FromProto(p *pb.UsageMinute) (Row, error) {
	if p == nil || p.Minute == nil || p.Minute.CheckValid() != nil || p.Minute.Nanos != 0 {
		return Row{}, fmt.Errorf("USAGE_INVALID_ROW")
	}
	return Row{ResourceType: p.ResourceType, ResourceID: strconv.FormatUint(p.ResourceId, 10), Minute: p.Minute.Seconds, Requests: p.Requests, BodyBytesOut: p.BodyBytesOut, BytesOut: p.BytesOut, BytesIn: p.BytesIn, OriginBytes: p.OriginBytes, CacheHits: p.CacheHits, Status2xx: p.Status_2Xx, Status3xx: p.Status_3Xx, Status4xx: p.Status_4Xx, Status5xx: p.Status_5Xx, Blocked: p.Blocked, PeakConnections: p.PeakConnections}, nil
}
func (r Row) Key() string { return fmt.Sprintf("%s:%s:%d", r.ResourceType, r.ResourceID, r.Minute) }
func Request(rows []Row) *pb.UsageRequest {
	p := &pb.UsageRequest{}
	for _, r := range rows {
		p.Minutes = append(p.Minutes, r.Proto())
	}
	return p
}
func Digest(req *pb.UsageRequest) (string, error) {
	if req == nil {
		return "", fmt.Errorf("USAGE_INVALID_BATCH")
	}
	raw, e := (proto.MarshalOptions{Deterministic: true}).Marshal(req)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}
func Validate(req *pb.UsageRequest, now time.Time) ([]Row, error) {
	if req == nil || len(req.Minutes) == 0 || len(req.Minutes) > MaxBatch {
		return nil, fmt.Errorf("USAGE_INVALID_BATCH")
	}
	rows := make([]Row, 0, len(req.Minutes))
	seen := map[string]bool{}
	for _, p := range req.Minutes {
		r, e := FromProto(p)
		if e != nil {
			return nil, e
		}
		if e = r.Validate(now); e != nil {
			return nil, e
		}
		if seen[r.Key()] {
			return nil, fmt.Errorf("USAGE_DUPLICATE_ROW")
		}
		seen[r.Key()] = true
		rows = append(rows, r)
	}
	return rows, nil
}
