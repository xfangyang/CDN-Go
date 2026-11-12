package data

import (
	"errors"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/agentproto"
)

const (
	packageConnectionFreshness = 30 * time.Second
	packageBandwidthFreshness  = 2 * time.Minute
)

func validPackageActivityTime(sample, now time.Time) bool {
	return !sample.After(now) && !sample.Before(now.Add(-packageConnectionFreshness))
}

func validPackageTrafficMinute(minute, now time.Time) bool {
	end := minute.Add(time.Minute)
	return minute.Unix() > 0 && minute.Equal(minute.Truncate(time.Minute)) &&
		!end.After(now) && !end.Before(now.Add(-packageBandwidthFreshness))
}

func packageActivityEvidence(nodeID uint64, now time.Time, sample *agentpb.PackageActivity) (*ent.NodePackageActivity, error) {
	if sample == nil || !biz.ValidNodeID(nodeID) {
		return nil, biz.AgentError("INVALID_REQUEST")
	}
	if err := agentproto.ValidatePackageActivity(sample.ConfigVersion, sample); err != nil {
		return nil, errors.Join(biz.AgentError("INVALID_REQUEST"), err)
	}
	row := &ent.NodePackageActivity{ID: nodeID, ConfigVersion: sample.ConfigVersion, ConfigSha256: sample.ConfigSha256,
		Connections: make(map[uint64]uint64), TrafficMinutes: make(map[uint64]map[int64]uint64)}
	if sample.SampledAt != nil {
		at := sample.SampledAt.AsTime()
		if validPackageActivityTime(at, now) {
			stamp := at.Truncate(time.Microsecond)
			row.SampledAt = &stamp
			for _, value := range sample.Connections {
				row.Connections[value.UserPackageId] = value.GetConnections()
			}
		}
	}
	for _, value := range sample.TrafficMinutes {
		at := value.Minute.AsTime()
		if !validPackageTrafficMinute(at, now) {
			continue
		}
		minutes := row.TrafficMinutes[value.UserPackageId]
		if minutes == nil {
			minutes = make(map[int64]uint64)
			row.TrafficMinutes[value.UserPackageId] = minutes
		}
		minutes[at.Unix()] = value.GetBytesOut()
	}
	return row, nil
}

func samePackageActivityConfig(a, b *ent.NodePackageActivity) bool {
	return a != nil && b != nil && a.ConfigVersion == b.ConfigVersion && a.ConfigSha256 == b.ConfigSha256
}

func mergePackageActivityEvidence(now time.Time, fresh, previous *ent.NodePackageActivity) {
	if !samePackageActivityConfig(fresh, previous) {
		return
	}
	if previous.SampledAt != nil && validPackageActivityTime(*previous.SampledAt, now) &&
		(fresh.SampledAt == nil || !fresh.SampledAt.After(*previous.SampledAt)) {
		fresh.SampledAt, fresh.Connections = previous.SampledAt, previous.Connections
	}
	for id, previousMinutes := range previous.TrafficMinutes {
		for minute, bytes := range previousMinutes {
			if !validPackageTrafficMinute(time.Unix(minute, 0), now) {
				continue
			}
			minutes := fresh.TrafficMinutes[id]
			if minutes == nil {
				minutes = make(map[int64]uint64)
				fresh.TrafficMinutes[id] = minutes
			}
			// A completed snapshot is immutable across heartbeat retries.
			minutes[minute] = bytes
		}
	}
}

func filterPackageActivityEvidence(row *ent.NodePackageActivity, allowed map[uint64]bool) {
	for id := range row.Connections {
		if !allowed[id] {
			delete(row.Connections, id)
		}
	}
	if len(row.Connections) == 0 {
		row.SampledAt = nil
	}
	for id := range row.TrafficMinutes {
		if !allowed[id] {
			delete(row.TrafficMinutes, id)
		}
	}
}
