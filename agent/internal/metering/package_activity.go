package metering

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/usageproto"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// OpenResty's cjson represents an empty Lua table as {}. A nil list means the
// runtime did not supply evidence; an empty list explicitly covers no packages.
type luaList[T any] []T

func (v *luaList[T]) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte("{}")) {
		*v = []T{}
		return nil
	}
	return json.Unmarshal(raw, (*[]T)(v))
}

type packageCount struct {
	ID          string  `json:"user_package_id"`
	Connections *uint64 `json:"connections,string"`
}

type packageBytes struct {
	ID       string  `json:"user_package_id"`
	BytesOut *uint64 `json:"bytes_out,string"`
}

type packageMinute struct {
	Minute   int64                 `json:"minute"`
	Packages luaList[packageBytes] `json:"packages"`
}

type packageReceipt struct {
	Version     string                 `json:"config_version"`
	SHA256      string                 `json:"config_sha256"`
	IDs         luaList[string]        `json:"user_package_ids"`
	SampledAtMS *int64                 `json:"sampled_at_ms,string"`
	Connections luaList[packageCount]  `json:"connections"`
	Minutes     luaList[packageMinute] `json:"traffic_minutes"`
}

// PackageActivity combines the two private runtime receipts only when both
// describe the same applied configuration. A valid idle package stays explicit.
func (s *LocalSource) PackageActivity(ctx context.Context, version uint64, digest string) (*pb.PackageActivity, error) {
	if version == 0 || !configbundle.ValidSHA(digest) {
		return nil, nil
	}
	var responses [2]rpcResult
	var errs [2]error
	var group sync.WaitGroup
	for i, kind := range []string{"site", "stream"} {
		group.Go(func() {
			responses[i], errs[i] = s.rpc(ctx, kind, "package_activity", 0, 0)
		})
	}
	group.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	return combinePackageActivity(responses[0].PackageActivity, responses[1].PackageActivity, version, digest, time.Now())
}

type packageEvidence struct {
	ids         map[uint64]bool
	connections map[uint64]uint64
	sampledAt   time.Time
	minutes     map[int64]map[uint64]uint64
}

func (r *packageReceipt) evidence(now time.Time) (packageEvidence, error) {
	evidence := packageEvidence{ids: make(map[uint64]bool), minutes: make(map[int64]map[uint64]uint64)}
	if r.IDs == nil || r.Minutes == nil {
		return packageEvidence{}, fmt.Errorf("PACKAGE_ACTIVITY_RECEIPT_INVALID")
	}
	for _, raw := range r.IDs {
		id, err := agentproto.ParseID(raw)
		if err != nil || evidence.ids[id] {
			return packageEvidence{}, fmt.Errorf("PACKAGE_ACTIVITY_RECEIPT_INVALID")
		}
		evidence.ids[id] = true
	}
	if r.SampledAtMS != nil && *r.SampledAtMS > 0 && r.Connections != nil {
		sampledAt := time.UnixMilli(*r.SampledAtMS).UTC()
		if !sampledAt.After(now) && now.Sub(sampledAt) <= 2*agentproto.HeartbeatInterval {
			counts := make(map[uint64]uint64, len(r.Connections))
			for _, item := range r.Connections {
				if !putEvidence(counts, evidence.ids, item.ID, item.Connections) {
					return packageEvidence{}, fmt.Errorf("PACKAGE_ACTIVITY_RECEIPT_INVALID")
				}
			}
			if len(counts) == len(evidence.ids) {
				evidence.connections, evidence.sampledAt = counts, sampledAt
			}
		}
	}
	seen := make(map[int64]bool, len(r.Minutes))
	for _, row := range r.Minutes {
		if !usageproto.ValidMinute(row.Minute, now) || now.Sub(time.Unix(row.Minute+60, 0)) > 2*time.Minute {
			continue
		}
		if seen[row.Minute] {
			return packageEvidence{}, fmt.Errorf("PACKAGE_ACTIVITY_RECEIPT_INVALID")
		}
		seen[row.Minute] = true
		if row.Packages == nil {
			continue
		}
		counts := make(map[uint64]uint64, len(row.Packages))
		for _, item := range row.Packages {
			if !putEvidence(counts, evidence.ids, item.ID, item.BytesOut) {
				return packageEvidence{}, fmt.Errorf("PACKAGE_ACTIVITY_RECEIPT_INVALID")
			}
		}
		if len(counts) == len(evidence.ids) {
			evidence.minutes[row.Minute] = counts
		}
	}
	return evidence, nil
}

func putEvidence(counts map[uint64]uint64, ids map[uint64]bool, raw string, value *uint64) bool {
	id, err := agentproto.ParseID(raw)
	_, duplicate := counts[id]
	if err != nil || !ids[id] || duplicate || value == nil || *value > usageproto.MaxCounter {
		return false
	}
	counts[id] = *value
	return true
}

func combinePackageActivity(http, stream *packageReceipt, version uint64, digest string, now time.Time) (*pb.PackageActivity, error) {
	wantVersion := strconv.FormatUint(version, 10)
	if http == nil || stream == nil || http.Version != wantVersion || stream.Version != wantVersion ||
		http.SHA256 != digest || stream.SHA256 != digest {
		return nil, nil
	}
	a, err := http.evidence(now)
	if err != nil {
		return nil, err
	}
	b, err := stream.evidence(now)
	if err != nil {
		return nil, err
	}
	maps.Copy(a.ids, b.ids)
	ids := slices.Sorted(maps.Keys(a.ids))
	out := &pb.PackageActivity{ConfigVersion: version, ConfigSha256: digest}
	if a.connections != nil && b.connections != nil && len(ids) != 0 {
		at := a.sampledAt
		if b.sampledAt.Before(at) {
			at = b.sampledAt
		}
		out.SampledAt = timestamppb.New(at)
		for _, id := range ids {
			out.Connections = append(out.Connections, &pb.PackageConnectionSample{UserPackageId: id,
				Connections: proto.Uint64(a.connections[id] + b.connections[id])})
		}
	}
	for _, minute := range slices.Sorted(maps.Keys(a.minutes)) {
		other, ok := b.minutes[minute]
		if !ok {
			continue
		}
		for _, id := range ids {
			out.TrafficMinutes = append(out.TrafficMinutes, &pb.PackageTrafficMinute{UserPackageId: id,
				Minute: timestamppb.New(time.Unix(minute, 0).UTC()), BytesOut: proto.Uint64(a.minutes[minute][id] + other[id])})
		}
	}
	if len(out.Connections) == 0 && len(out.TrafficMinutes) == 0 {
		return nil, nil
	}
	return out, nil
}
