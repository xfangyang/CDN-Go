package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageusageadjustment"
	"cdn-go/app/admin/service/internal/data/ent/usagepackageminute"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/app/admin/service/internal/data/ent/usertrafficpack"

	entsql "entgo.io/ent/dialect/sql"
)

type attributedPackageMinute struct {
	at   time.Time
	body int64
}

func readAttributedPackageMinutes(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, from, until time.Time) (result []attributedPackageMinute, err error) {
	rows, err := tx.Client().QueryContext(ctx, `
		SELECT minute, LEAST(SUM(body_bytes_out), 9223372036854775807)::bigint
		FROM cdn_usage_minute
		WHERE user_package_id = $1 AND user_id = $2 AND minute >= $3 AND minute < $4
		GROUP BY minute ORDER BY minute`, p.ID, p.UserID, from, until)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var row attributedPackageMinute
		if err = rows.Scan(&row.at, &row.body); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

type packageUsageReplay struct {
	month  time.Time
	totals biz.PackageUsageTotals
	zone   *time.Location
}

func (replay *packageUsageReplay) advance(at time.Time) {
	month := biz.PackageMonthStart(at, replay.zone)
	if !month.Equal(replay.month) {
		replay.month = month
		replay.totals = biz.PackageUsageTotals{}
	}
}

func (replay *packageUsageReplay) adjust(entry *ent.PackageUsageAdjustment) {
	replay.advance(entry.OccurredAt)
	replay.totals = replay.totals.Adjust(entry.DeltaBytes)
}

// Begin at the last checkpoint before the changed suffix. A same-instant
// adjustment follows the minute, so include that adjustment when resuming.
func (r *UserPackageRepo) packageUsageReplayStart(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, first, from, now time.Time) (packageUsageReplay, []*ent.PackageUsageAdjustment, error) {
	replay := packageUsageReplay{month: first, zone: r.zone}
	start := first
	previous, err := tx.UsagePackageMinute.Query().Where(usagepackageminute.UserPackageIDEQ(p.ID),
		usagepackageminute.MinuteGTE(first.Truncate(time.Minute)), usagepackageminute.MinuteLT(from)).
		Order(usagepackageminute.ByMinute(entsql.OrderDesc())).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return replay, nil, err
	}
	if previous != nil {
		start = usageMinuteAt(previous.Minute)
		replay.totals = biz.PackageUsageTotals{
			RawBytes: previous.MonthRawBytes, UsedBytes: previous.MonthUsedBytes, PoolBytes: previous.MonthPoolBytes,
		}
	}
	adjustments, err := tx.PackageUsageAdjustment.Query().Where(packageusageadjustment.UserPackageIDEQ(p.ID),
		packageusageadjustment.OccurredAtGTE(start), packageusageadjustment.OccurredAtLTE(now)).
		Order(packageusageadjustment.ByOccurredAt(), packageusageadjustment.ByID()).All(ctx)
	return replay, adjustments, err
}

func packageTrafficBalances(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, since time.Time) ([]*ent.UserTrafficPack, []biz.TrafficPackBalance, error) {
	packs, err := tx.UserTrafficPack.Query().Where(usertrafficpack.UserPackageIDEQ(p.ID),
		usertrafficpack.UserIDEQ(p.UserID), usertrafficpack.ExpiresAtGT(since)).Order(usertrafficpack.ByID()).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	balances := make([]biz.TrafficPackBalance, 0, len(packs))
	for _, pack := range packs {
		balances = append(balances, biz.TrafficPackBalance{
			ID: pack.ID, PurchasedAt: pack.PurchasedAt, ExpiresAt: pack.ExpiresAt, RemainingBytes: pack.RemainingBytes,
		})
	}
	return packs, balances, nil
}

// Reopen only allocations being replayed. Opening balances retain debits
// in earlier minutes, including previous months and expired periods.
func reopenPackageTrafficBalances(packs []*ent.UserTrafficPack, balances []biz.TrafficPackBalance, old []*ent.UsagePackageMinute) (map[uint64]int, error) {
	indexes := make(map[uint64]int, len(balances))
	for i, balance := range balances {
		indexes[balance.ID] = i
	}
	for _, minute := range old {
		var debits []biz.TrafficPackDebit
		if err := json.Unmarshal(minute.PackDebits, &debits); err != nil {
			return nil, err
		}
		for _, debit := range debits {
			i, found := indexes[debit.PackID]
			if !found || debit.Bytes <= 0 || debit.Bytes > packs[i].TrafficBytes-balances[i].RemainingBytes {
				return nil, fmt.Errorf("invalid traffic pack allocation for package minute %d", minute.ID)
			}
			balances[i].RemainingBytes += debit.Bytes
		}
	}
	return indexes, nil
}

// U-086: deleted packages accept dirt only for a UTC minute already complete at deletion.
func markPackageUsageDirtyTx(ctx context.Context, tx *ent.Tx, packageID uint64, minute time.Time) error {
	_, err := tx.Client().ExecContext(ctx, `
		INSERT INTO cdn_package_usage_dirty (user_package_id, minute)
		SELECT id, $2 FROM cdn_user_package WHERE id = $1
		  AND (status <> $3 OR $2::timestamptz + interval '1 minute' <= deleted_at)
		ON CONFLICT (user_package_id) DO UPDATE
		SET minute = LEAST(cdn_package_usage_dirty.minute, EXCLUDED.minute)`, packageID, minute, userpackage.StatusDELETED)
	return err
}

func persistPackageUsageMinute(ctx context.Context, tx *ent.Tx, packageID uint64, raw attributedPackageMinute, old *ent.UsagePackageMinute,
	state usagepackageminute.State, allocation biz.PackageTrafficAllocation, totals biz.PackageUsageTotals) error {
	debits, err := json.Marshal(append([]biz.TrafficPackDebit{}, allocation.PackDebits...))
	if err != nil {
		return err
	}
	if old != nil {
		if old.State == state && old.BodyBytes == raw.body && old.PoolDebit == allocation.MonthlyBytes &&
			old.UncoveredBytes == allocation.UncoveredBytes && old.MonthRawBytes == totals.RawBytes &&
			old.MonthUsedBytes == totals.UsedBytes && old.MonthPoolBytes == totals.PoolBytes {
			// PostgreSQL jsonb normalizes key order and whitespace.
			var oldDebits []biz.TrafficPackDebit
			if err = json.Unmarshal(old.PackDebits, &oldDebits); err != nil {
				return err
			}
			if slices.Equal(oldDebits, allocation.PackDebits) {
				return nil
			}
		}
		return tx.UsagePackageMinute.UpdateOne(old).SetState(state).SetBodyBytes(raw.body).
			SetPoolDebit(allocation.MonthlyBytes).SetUncoveredBytes(allocation.UncoveredBytes).SetPackDebits(debits).
			SetMonthRawBytes(totals.RawBytes).SetMonthUsedBytes(totals.UsedBytes).SetMonthPoolBytes(totals.PoolBytes).Exec(ctx)
	}
	return tx.UsagePackageMinute.Create().SetUserPackageID(packageID).SetMinute(raw.at).SetState(state).SetBodyBytes(raw.body).
		SetPoolDebit(allocation.MonthlyBytes).SetUncoveredBytes(allocation.UncoveredBytes).SetPackDebits(debits).
		SetMonthRawBytes(totals.RawBytes).SetMonthUsedBytes(totals.UsedBytes).SetMonthPoolBytes(totals.PoolBytes).Exec(ctx)
}

func (r *UserPackageRepo) replayPackageMinutes(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, from, now time.Time) (biz.PackageUsageTotals, error) {
	end := now.Truncate(time.Minute)
	first := biz.PackageMonthStart(usageMinuteAt(from), r.zone)
	replay, adjustments, err := r.packageUsageReplayStart(ctx, tx, p, first, from, now)
	if err != nil {
		return replay.totals, err
	}
	history, err := loadPackageUsageHistory(ctx, tx, p)
	if err != nil {
		return replay.totals, err
	}
	minutes, err := readAttributedPackageMinutes(ctx, tx, p, from, end)
	if err != nil {
		return replay.totals, err
	}
	old, err := tx.UsagePackageMinute.Query().Where(usagepackageminute.UserPackageIDEQ(p.ID),
		usagepackageminute.MinuteGTE(from), usagepackageminute.MinuteLT(end)).All(ctx)
	if err != nil {
		return replay.totals, err
	}
	packs, balances, err := packageTrafficBalances(ctx, tx, p, usageMinuteAt(from))
	if err != nil {
		return replay.totals, err
	}
	packIndexes, err := reopenPackageTrafficBalances(packs, balances, old)
	if err != nil {
		return replay.totals, err
	}
	oldByMinute := make(map[int64]*ent.UsagePackageMinute, len(old))
	for _, entry := range old {
		oldByMinute[entry.Minute.Unix()] = entry
	}
	// Replaying recent source revisions must not erase an already accounted
	// minute when raw history has been archived.
	seen := make(map[int64]bool, len(minutes))
	for _, minute := range minutes {
		seen[minute.at.Unix()] = true
	}
	for _, entry := range old {
		if !seen[entry.Minute.Unix()] {
			minutes = append(minutes, attributedPackageMinute{at: entry.Minute, body: entry.BodyBytes})
		}
	}
	slices.SortFunc(minutes, func(a, b attributedPackageMinute) int { return a.at.Compare(b.at) })

	for _, minute := range minutes {
		at := usageMinuteAt(minute.at)
		for len(adjustments) > 0 && adjustments[0].OccurredAt.Before(at) {
			replay.adjust(adjustments[0])
			adjustments = adjustments[1:]
		}
		replay.advance(at)
		state, quota, err := history.quotaAt(at)
		if err != nil {
			return replay.totals, err
		}
		var allocation biz.PackageTrafficAllocation
		if state == usagepackageminute.StateACCOUNTED {
			replay.totals, allocation, err = replay.totals.Allocate(quota, minute.body, at, balances)
			if err != nil {
				return replay.totals, err
			}
			for _, debit := range allocation.PackDebits {
				balances[packIndexes[debit.PackID]].RemainingBytes -= debit.Bytes
			}
		} else {
			replay.totals = replay.totals.RecordRaw(minute.body)
		}
		if err = persistPackageUsageMinute(ctx, tx, p.ID, minute, oldByMinute[minute.at.Unix()], state, allocation, replay.totals); err != nil {
			return replay.totals, err
		}
	}
	for _, entry := range adjustments {
		replay.adjust(entry)
	}
	replay.advance(now)
	for i, pack := range packs {
		if balances[i].RemainingBytes == pack.RemainingBytes {
			continue
		}
		if err = tx.UserTrafficPack.UpdateOne(pack).AddRemainingBytes(balances[i].RemainingBytes - pack.RemainingBytes).Exec(ctx); err != nil {
			return replay.totals, err
		}
	}
	return replay.totals, nil
}
