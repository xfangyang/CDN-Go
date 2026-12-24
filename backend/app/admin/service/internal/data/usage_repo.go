package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/pkg/usageproto"
)

// UsageOwnershipSource checks whether the node is authorized to report the resource
// and proves the user and package effective at asOf in the supplied transaction.
// An authorized route may return two zero IDs when its historical binding cannot
// be proven. M6 supplies the production sources. / U-077：路由授权与历史归属分别核验。
type UsageOwnershipSource interface {
	Owner(ctx context.Context, client *ent.Client, nodeID uint64, resourceType string, resourceID uint64, asOf time.Time) (userID, packageID uint64, authorized bool, err error)
}

type UsageRepo struct {
	Agents    *NodeAgentRepo
	Telemetry *NodeMetricRepo
	Sources   []UsageOwnershipSource
}

type usageMinuteKey struct {
	nodeID       uint64
	resourceType string
	resourceID   uint64
	minute       time.Time
}

type usageMinuteOwner struct {
	userID, packageID uint64
}

// PostgreSQL timestamps have microsecond precision. / U-077：取 UTC 分钟内可表示的最后一刻。
func usageMinuteAt(minute time.Time) time.Time {
	return minute.UTC().Add(time.Minute - time.Microsecond)
}

func (r *UsageRepo) minuteOwner(ctx context.Context, client *ent.Client, key usageMinuteKey) (usageMinuteOwner, error) {
	asOf := usageMinuteAt(key.minute)
	var owner usageMinuteOwner
	authorized := false
	for _, source := range r.Sources {
		userID, packageID, permits, err := source.Owner(ctx, client, key.nodeID, key.resourceType, key.resourceID, asOf)
		if err != nil {
			return usageMinuteOwner{}, err
		}
		if !permits {
			continue
		}
		if authorized || (userID == 0) != (packageID == 0) || userID > math.MaxInt64 || packageID > math.MaxInt64 {
			return usageMinuteOwner{}, biz.AgentError("INVALID_REQUEST")
		}
		authorized = true
		owner = usageMinuteOwner{userID: userID, packageID: packageID}
	}
	if !authorized {
		return usageMinuteOwner{}, biz.AgentError("INVALID_REQUEST")
	}
	return owner, nil
}

func (r *UsageRepo) StoreUsage(ctx context.Context, nodeID uint64, rows []usageproto.Row) error {
	if r == nil || r.Agents == nil || r.Agents.Store == nil || r.Telemetry == nil {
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
		client := tx.Client()
		if _, err := r.Agents.active(ctx, client, nodeID, true); err != nil {
			return err
		}
		reporter, err := nodeRow(ctx, client, nodeID)
		if err != nil {
			return err
		}
		secondLayer := reporter.Type != nil && *reporter.Type == node.TypeL2
		writes := make([]struct {
			key   usageMinuteKey
			owner usageMinuteOwner
		}, len(rows))
		now := r.Agents.Store.Now().UTC()
		for i, row := range rows {
			if err := row.Validate(now); err != nil {
				return biz.AgentError("INVALID_REQUEST")
			}
			id, _ := strconv.ParseUint(row.ResourceID, 10, 63)
			key := usageMinuteKey{nodeID: nodeID, resourceType: row.ResourceType, resourceID: id, minute: time.Unix(row.Minute, 0).UTC()}
			owner, err := r.minuteOwner(ctx, client, key)
			if err != nil {
				return err
			}
			writes[i].key, writes[i].owner = key, owner
		}
		dirty := make(map[uint64]time.Time)
		for i, row := range rows {
			write := &writes[i]
			owner, err := upsertUsageMinute(ctx, client, write.key, row, write.owner, secondLayer && row.ResourceType == "site")
			if err != nil {
				return err
			}
			write.owner = owner
			if earliest := dirty[owner.packageID]; owner.packageID != 0 && (earliest.IsZero() || write.key.minute.Before(earliest)) {
				dirty[owner.packageID] = write.key.minute
			}
		}
		for _, packageID := range slices.Sorted(maps.Keys(dirty)) {
			if err := markPackageUsageDirtyTx(ctx, tx, packageID, dirty[packageID]); err != nil {
				return err
			}
		}
		for i, row := range rows {
			if err := r.projectMinute(ctx, tx, nodeID, row, writes[i].owner); err != nil {
				return err
			}
		}
		return nil
	})
}

// Preserve the first proven owner under the same row lock that replaces the totals.
// U-077 / R-USE-01：在覆盖计量数据的同一行锁下保留首次证实的归属。
func upsertUsageMinute(ctx context.Context, client *ent.Client, key usageMinuteKey, row usageproto.Row, candidate usageMinuteOwner, secondLayer bool) (owner usageMinuteOwner, err error) {
	rows, err := client.QueryContext(ctx, `
		INSERT INTO cdn_usage_minute (
			node_id, resource_type, resource_id, minute, requests, body_bytes_out,
			bytes_out, bytes_in, origin_bytes, cache_hits, status_2xx, status_3xx,
			status_4xx, status_5xx, blocked, peak_connections, user_id, user_package_id, second_layer
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		ON CONFLICT (node_id, resource_type, resource_id, minute) DO UPDATE SET
			requests = EXCLUDED.requests, body_bytes_out = EXCLUDED.body_bytes_out,
			bytes_out = EXCLUDED.bytes_out, bytes_in = EXCLUDED.bytes_in,
			origin_bytes = EXCLUDED.origin_bytes, cache_hits = EXCLUDED.cache_hits,
			status_2xx = EXCLUDED.status_2xx, status_3xx = EXCLUDED.status_3xx,
			status_4xx = EXCLUDED.status_4xx, status_5xx = EXCLUDED.status_5xx,
			blocked = EXCLUDED.blocked, peak_connections = EXCLUDED.peak_connections,
			user_id = COALESCE(cdn_usage_minute.user_id, EXCLUDED.user_id),
			user_package_id = COALESCE(cdn_usage_minute.user_package_id, EXCLUDED.user_package_id)
		RETURNING COALESCE(user_id, 0), COALESCE(user_package_id, 0)`,
		key.nodeID, key.resourceType, key.resourceID, key.minute, row.Requests, row.BodyBytesOut,
		row.BytesOut, row.BytesIn, row.OriginBytes, row.CacheHits, row.Status2xx, row.Status3xx,
		row.Status4xx, row.Status5xx, row.Blocked, row.PeakConnections,
		sql.NullInt64{Int64: int64(candidate.userID), Valid: candidate.userID != 0},
		sql.NullInt64{Int64: int64(candidate.packageID), Valid: candidate.packageID != 0}, secondLayer)
	if err != nil {
		return owner, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return owner, errors.Join(sql.ErrNoRows, rows.Err())
	}
	if err = rows.Scan(&owner.userID, &owner.packageID); err != nil {
		return owner, err
	}
	return owner, rows.Err()
}

func (r *UsageRepo) projectMinute(ctx context.Context, tx *ent.Tx, nodeID uint64, row usageproto.Row, owner usageMinuteOwner) error {
	if owner.packageID == 0 {
		return nil
	}
	document := map[string]any{
		"@timestamp":       time.Unix(row.Minute, 0).UTC().Format(time.RFC3339),
		"node_id":          strconv.FormatUint(nodeID, 10),
		"resource_type":    row.ResourceType,
		"resource_id":      row.ResourceID,
		"user_id":          strconv.FormatUint(owner.userID, 10),
		"user_package_id":  strconv.FormatUint(owner.packageID, 10),
		"requests":         row.Requests,
		"body_bytes_out":   row.BodyBytesOut,
		"bytes_out":        row.BytesOut,
		"bytes_in":         row.BytesIn,
		"origin_bytes":     row.OriginBytes,
		"cache_hits":       row.CacheHits,
		"status_2xx":       row.Status2xx,
		"status_3xx":       row.Status3xx,
		"status_4xx":       row.Status4xx,
		"status_5xx":       row.Status5xx,
		"blocked":          row.Blocked,
		"peak_connections": row.PeakConnections,
		"bandwidth_bps":    float64(row.BytesOut) * 8 / 60,
	}
	document[row.ResourceType+"_id"] = row.ResourceID
	return r.Telemetry.record(ctx, tx, nodeID, "cdn-stat-minute", fmt.Sprintf("%d:%s", nodeID, row.Key()), document)
}
