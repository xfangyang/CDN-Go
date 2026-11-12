package data

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/usageproto"
)

// BackfillMinuteOwnershipTx fills the owner of one existing pending minute in a
// trusted maintenance transaction. The source still must authorize this node and
// resource and prove the historical owner. The caller must roll back on error.
// U-077：内部补齐单行的历史归属，计量原值保留，归属和投递同事务生效。
func (r *UsageRepo) BackfillMinuteOwnershipTx(ctx context.Context, tx *ent.Tx, nodeID uint64, resourceType string, resourceID uint64, minute time.Time) (bool, error) {
	if r == nil || r.Agents == nil || r.Agents.Store == nil || r.Telemetry == nil || tx == nil {
		return false, biz.AgentError("UNAVAILABLE")
	}
	if !biz.ValidNodeID(nodeID) || resourceID == 0 || resourceID > math.MaxInt64 ||
		(resourceType != "site" && resourceType != "stream") || minute.Nanosecond() != 0 ||
		!usageproto.ValidMinute(minute.Unix(), r.Agents.Store.Now()) {
		return false, biz.AgentError("INVALID_REQUEST")
	}
	key := usageMinuteKey{nodeID: nodeID, resourceType: resourceType, resourceID: resourceID, minute: minute.UTC()}
	client := tx.Client()
	owner, err := r.minuteOwner(ctx, client, key)
	if err != nil || owner.packageID == 0 {
		return false, err
	}
	if license := r.Agents.Store.License; license != nil {
		if err := license.CheckWriteClient(ctx, client); err != nil {
			return false, err
		}
	}
	row, changed, err := fillUsageMinuteOwner(ctx, client, key, owner)
	if err != nil || !changed {
		return false, err
	}
	if err := markPackageUsageDirtyTx(ctx, tx, owner.packageID, key.minute); err != nil {
		return false, err
	}
	if err := r.projectMinute(ctx, tx, nodeID, row, owner); err != nil {
		return false, err
	}
	return true, nil
}

func fillUsageMinuteOwner(ctx context.Context, client *ent.Client, key usageMinuteKey, owner usageMinuteOwner) (row usageproto.Row, changed bool, err error) {
	rows, err := client.QueryContext(ctx, `
		UPDATE cdn_usage_minute SET user_id = $5, user_package_id = $6
		WHERE node_id = $1 AND resource_type = $2 AND resource_id = $3 AND minute = $4
			AND user_id IS NULL AND user_package_id IS NULL
		RETURNING requests, body_bytes_out, bytes_out, bytes_in, origin_bytes, cache_hits,
			status_2xx, status_3xx, status_4xx, status_5xx, blocked, peak_connections`,
		key.nodeID, key.resourceType, key.resourceID, key.minute, owner.userID, owner.packageID)
	if err != nil {
		return row, false, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return row, false, rows.Err()
	}
	row.ResourceType, row.ResourceID, row.Minute = key.resourceType, strconv.FormatUint(key.resourceID, 10), key.minute.Unix()
	err = rows.Scan(&row.Requests, &row.BodyBytesOut, &row.BytesOut, &row.BytesIn, &row.OriginBytes, &row.CacheHits,
		&row.Status2xx, &row.Status3xx, &row.Status4xx, &row.Status5xx, &row.Blocked, &row.PeakConnections)
	if err != nil {
		return row, false, err
	}
	return row, true, rows.Err()
}
