package data

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageusagedirty"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	appViewer "cdn-go/pkg/entgo/viewer"
)

func (r *UserPackageRepo) packageUsageTime() time.Time {
	return r.dns.Nodes.Now().UTC().Truncate(time.Microsecond)
}

func (r *UserPackageRepo) lockPackageUsageRow(ctx context.Context, tx *ent.Tx, id uint64) (*ent.UserPackage, error) {
	query := tx.UserPackage.Query().Where(userpackage.IDEQ(id))
	if r.dns.Nodes.driver == "postgres" {
		query.ForUpdate()
	}
	return query.Only(ctx)
}

func (r *UserPackageRepo) packageUsageDirtyForUpdate(ctx context.Context, tx *ent.Tx, id uint64) (*ent.PackageUsageDirty, error) {
	query := tx.PackageUsageDirty.Query().Where(packageusagedirty.IDEQ(id))
	if r.dns.Nodes.driver == "postgres" {
		query.ForUpdate()
	}
	return query.Only(ctx)
}

func (r *UserPackageRepo) packageUsageTotalsTx(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, now time.Time) (biz.PackageUsageTotals, error) {
	dirty, err := r.packageUsageDirtyForUpdate(ctx, tx, p.ID)
	if err != nil && !ent.IsNotFound(err) {
		return biz.PackageUsageTotals{}, err
	}
	if dirty != nil && dirty.Minute.Before(now.Truncate(time.Minute)) {
		totals, err := r.replayPackageMinutes(ctx, tx, p, dirty.Minute, now)
		if err != nil {
			return totals, err
		}
		// Ingest writes the source and this marker in one transaction. An
		// ingest waiting on this lock leaves its new marker after commit.
		return totals, tx.PackageUsageDirty.DeleteOneID(p.ID).Exec(ctx)
	}
	replay, adjustments, err := r.packageUsageReplayStart(ctx, tx, p, biz.PackageMonthStart(now, r.zone), now.Truncate(time.Minute), now)
	if err != nil {
		return replay.totals, err
	}
	for _, entry := range adjustments {
		replay.adjust(entry)
	}
	return replay.totals, nil
}

type packageUsageUpdate uint8

const (
	packageUsageRefresh packageUsageUpdate = iota
	packageUsageAdjustment
	packageUsageChange
)

func (r *UserPackageRepo) updatePackageUsageState(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, totals biz.PackageUsageTotals, now time.Time, mode packageUsageUpdate) (*ent.UserPackage, error) {
	base, err := soldPackageBaseSnapshot(p)
	if err != nil {
		return nil, err
	}
	grants, err := readActiveUpgrades(ctx, tx.Client(), p, now)
	if err != nil {
		return nil, err
	}
	upgrades, err := biz.SumPackageUpgrades(grants)
	if err != nil {
		return nil, err
	}
	effective, err := upgrades.ApplyTo(base)
	if err != nil {
		return nil, err
	}
	reviewAt := biz.PackageNextMonthStart(now, r.zone)
	exhausted := false
	quota := effective.TrafficQuotaBytes
	if p.StopOnExhausted && quota > 0 && totals.PoolBytes >= quota {
		_, balances, err := packageTrafficBalances(ctx, tx, p, now)
		if err != nil {
			return nil, err
		}
		var packExpiry time.Time
		exhausted, packExpiry = biz.PackageUsageThreshold(quota, totals.PoolBytes, now, balances)
		if !packExpiry.IsZero() && packExpiry.Before(reviewAt) {
			reviewAt = packExpiry
		}
	}
	month := biz.PackageMonthStart(now, r.zone)
	reasons := biz.PackageReasons(p.DisableReasons, "TRAFFIC_EXHAUSTED", exhausted)
	changed := !slices.Equal(reasons, p.DisableReasons)
	if mode != packageUsageAdjustment && !changed && p.UsedBytes == totals.UsedBytes && p.CurrentMonthStart.Equal(month) &&
		p.UsageReviewAt != nil && p.UsageReviewAt.Equal(reviewAt) {
		return p, nil
	}
	update := tx.UserPackage.UpdateOne(p).SetUsedBytes(totals.UsedBytes).SetCurrentMonthStart(month).SetUsageReviewAt(reviewAt)
	if mode != packageUsageChange && (mode == packageUsageAdjustment || changed) {
		if err = nextUserPackageRevision(p); err != nil {
			return nil, err
		}
		update.AddRevision(1)
	}
	if changed {
		update.SetDisableReasons(reasons).SetStatus(packageStatus(reasons))
	}
	p, err = update.Save(ctx)
	if err == nil && changed && mode != packageUsageChange {
		err = r.recordConfig(ctx, tx, p, "PACKAGE_TRAFFIC")
	}
	return p, err
}

func (r *UserPackageRepo) refreshPackageUsageTx(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, now time.Time) (*ent.UserPackage, error) {
	return r.refreshPackageUsage(ctx, tx, p, now, packageUsageRefresh)
}

// The change transaction owns the revision and config intent. R-PKG-19/20.
func (r *UserPackageRepo) refreshPackageUsageForChangeTx(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, now time.Time) (*ent.UserPackage, error) {
	return r.refreshPackageUsage(ctx, tx, p, now, packageUsageChange)
}

func (r *UserPackageRepo) refreshPackageUsage(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, now time.Time, mode packageUsageUpdate) (*ent.UserPackage, error) {
	totals, err := r.packageUsageTotalsTx(ctx, tx, p, now)
	if err != nil {
		return nil, err
	}
	return r.updatePackageUsageState(ctx, tx, p, totals, now, mode)
}

// U-086: replay through deletion without applying any current service state.
func (r *UserPackageRepo) replayDeletedPackageUsageTx(ctx context.Context, tx *ent.Tx, p *ent.UserPackage) error {
	dirty, err := r.packageUsageDirtyForUpdate(ctx, tx, p.ID)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if p.DeletedAt != nil && !dirty.Minute.Add(time.Minute).After(*p.DeletedAt) {
		if _, err = r.replayPackageMinutes(ctx, tx, p, dirty.Minute, p.DeletedAt.UTC()); err != nil {
			return err
		}
	}
	return tx.PackageUsageDirty.DeleteOneID(p.ID).Exec(ctx)
}

func (r *UserPackageRepo) AdjustUsage(ctx context.Context, req *pb.AdjustUserPackageUsageRequest, actor uint32) (*pb.AdminUserPackage, error) {
	if req == nil || !biz.ValidNodeID(req.Id) || !biz.ValidNodeID(req.Revision) ||
		req.TargetUsedBytes == nil || req.GetTargetUsedBytes() < 0 || actor == 0 {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" || !utf8.ValidString(reason) || utf8.RuneCountInString(reason) > 512 || strings.ContainsRune(reason, 0) {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	var result *pb.AdminUserPackage
	err := r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, err := r.lockPackageUsageRow(ctx, tx, req.Id)
		if ent.IsNotFound(err) {
			return biz.UserPackageError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = writableUserPackage(p, req.Revision); err != nil {
			return err
		}
		now := r.packageUsageTime()
		totals, err := r.packageUsageTotalsTx(ctx, tx, p, now)
		if err != nil {
			return err
		}
		delta := req.GetTargetUsedBytes() - totals.UsedBytes
		err = tx.PackageUsageAdjustment.Create().SetUserPackageID(p.ID).SetActorID(actor).SetOccurredAt(now).
			SetMonthStart(biz.PackageMonthStart(now, r.zone)).SetPreviousBytes(totals.UsedBytes).
			SetTargetBytes(req.GetTargetUsedBytes()).SetDeltaBytes(delta).SetReason(reason).Exec(ctx)
		if err != nil {
			return err
		}
		p, err = r.updatePackageUsageState(ctx, tx, p, totals.Adjust(delta), now, packageUsageAdjustment)
		if err != nil {
			return err
		}
		result, err = r.adminPackageDTO(ctx, tx.Client(), p)
		return err
	})
	return result, err
}

func (r *UserPackageRepo) duePackageUsage(ctx context.Context, after uint64, now time.Time) (ids []uint64, err error) {
	rows, err := r.dns.Nodes.client.QueryContext(ctx, `
		SELECT id FROM (
			SELECT user_package_id AS id FROM cdn_package_usage_dirty WHERE minute < $1
			UNION
			SELECT id FROM cdn_user_package
				WHERE status <> $2 AND (usage_review_at IS NULL OR usage_review_at <= $3)
		) AS due WHERE id > $4 ORDER BY id LIMIT 128`, now.Truncate(time.Minute), userpackage.StatusDELETED, now, after)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id uint64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SweepPackageUsage processes only dirty accounts and time boundaries due
// for review. Each package has its own transaction and durable retry marker.
func (r *UserPackageRepo) SweepPackageUsage(ctx context.Context) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.packageUsageTime()
	var last uint64
	var failures error
	for ctx.Err() == nil {
		ids, err := r.duePackageUsage(ctx, last, now)
		if err != nil || len(ids) == 0 {
			return errors.Join(failures, err)
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				break
			}
			last = id
			err = r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
				p, err := r.lockPackageUsageRow(ctx, tx, id)
				if ent.IsNotFound(err) {
					_, err = tx.PackageUsageDirty.Delete().Where(packageusagedirty.IDEQ(id)).Exec(ctx)
					return err
				}
				if err != nil {
					return err
				}
				if p.Status == userpackage.StatusDELETED {
					return r.replayDeletedPackageUsageTx(ctx, tx, p)
				}
				_, err = r.refreshPackageUsageTx(ctx, tx, p, now)
				return err
			})
			if biz.IsLicenseReadOnly(err) {
				return errors.Join(failures, err)
			}
			if err != nil {
				failures = errors.Join(failures, fmt.Errorf("reconcile package %d usage: %w", id, err))
			}
		}
	}
	return errors.Join(failures, ctx.Err())
}
