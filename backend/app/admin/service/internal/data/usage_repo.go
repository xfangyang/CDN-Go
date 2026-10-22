package data

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/usageproto"
)

// UsageOwnershipSource must check the real resource and its authorized node routing
// inside this transaction. M6 supplies production sources; absent sources deny all.
// M3 controlled fixtures implement this seam without inserting production demo sites.
type UsageOwnershipSource interface {
	Owner(context.Context, *ent.Client, uint64, string, uint64) (userID, packageID uint64, found bool, err error)
}
type UsageRepo struct {
	Agents    *NodeAgentRepo
	Telemetry *NodeMetricRepo
	Sources   []UsageOwnershipSource
}

func (r *UsageRepo) StoreUsage(ctx context.Context, nodeID uint64, rows []usageproto.Row) error {
	if r == nil || r.Agents == nil || r.Telemetry == nil {
		return biz.AgentError("UNAVAILABLE")
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b usageproto.Row) int {
		if a.Key() < b.Key() {
			return -1
		}
		if a.Key() > b.Key() {
			return 1
		}
		return 0
	})
	ctx = biz.WithAgentIngest(ctx)
	return r.Agents.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.Agents.active(ctx, tx.Client(), nodeID, true); e != nil {
			return e
		}
		for _, row := range rows {
			if e := row.Validate(r.Agents.Store.Now().UTC()); e != nil {
				return biz.AgentError("INVALID_REQUEST")
			}
			id, _ := strconv.ParseUint(row.ResourceID, 10, 63)
			var user, pack uint64
			found := false
			for _, source := range r.Sources {
				u, p, ok, e := source.Owner(ctx, tx.Client(), nodeID, row.ResourceType, id)
				if e != nil {
					return e
				}
				if ok {
					if found {
						return biz.AgentError("INVALID_REQUEST")
					}
					found = true
					user = u
					pack = p
				}
			}
			if !found || user == 0 || pack == 0 {
				return biz.AgentError("INVALID_REQUEST")
			}
			values := []any{nodeID, row.ResourceType, id, time.Unix(row.Minute, 0).UTC(), row.Requests, row.BodyBytesOut, row.BytesOut, row.BytesIn, row.OriginBytes, row.CacheHits, row.Status2xx, row.Status3xx, row.Status4xx, row.Status5xx, row.Blocked, row.PeakConnections}
			// The actual primary key is the four business columns; retries replace totals.
			_, e := tx.Client().ExecContext(ctx, `INSERT INTO cdn_usage_minute (node_id,resource_type,resource_id,minute,requests,body_bytes_out,bytes_out,bytes_in,origin_bytes,cache_hits,status_2xx,status_3xx,status_4xx,status_5xx,blocked,peak_connections) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT (node_id,resource_type,resource_id,minute) DO UPDATE SET requests=EXCLUDED.requests,body_bytes_out=EXCLUDED.body_bytes_out,bytes_out=EXCLUDED.bytes_out,bytes_in=EXCLUDED.bytes_in,origin_bytes=EXCLUDED.origin_bytes,cache_hits=EXCLUDED.cache_hits,status_2xx=EXCLUDED.status_2xx,status_3xx=EXCLUDED.status_3xx,status_4xx=EXCLUDED.status_4xx,status_5xx=EXCLUDED.status_5xx,blocked=EXCLUDED.blocked,peak_connections=EXCLUDED.peak_connections`, values...)
			if e != nil {
				return e
			}
			document := map[string]any{"@timestamp": time.Unix(row.Minute, 0).UTC().Format(time.RFC3339), "node_id": strconv.FormatUint(nodeID, 10), "resource_type": row.ResourceType, "resource_id": row.ResourceID, "user_id": strconv.FormatUint(user, 10), "user_package_id": strconv.FormatUint(pack, 10), "requests": row.Requests, "body_bytes_out": row.BodyBytesOut, "bytes_out": row.BytesOut, "bytes_in": row.BytesIn, "origin_bytes": row.OriginBytes, "cache_hits": row.CacheHits, "status_2xx": row.Status2xx, "status_3xx": row.Status3xx, "status_4xx": row.Status4xx, "status_5xx": row.Status5xx, "blocked": row.Blocked, "peak_connections": row.PeakConnections, "bandwidth_bps": float64(row.BytesOut) * 8 / 60}
			document[row.ResourceType+"_id"] = row.ResourceID
			if e = r.Telemetry.record(ctx, tx, nodeID, "cdn-stat-minute", fmt.Sprintf("%d:%s", nodeID, row.Key()), document); e != nil {
				return e
			}
		}
		return nil
	})
}
