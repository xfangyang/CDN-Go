package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageusagequota"
	"cdn-go/app/admin/service/internal/data/ent/usagepackageminute"
	"cdn-go/app/admin/service/internal/data/ent/userpackageterm"
	"cdn-go/app/admin/service/internal/data/ent/userupgradepack"
)

type packageUsageHistory struct {
	started  time.Time
	terms    []*ent.UserPackageTerm
	quotas   []*ent.PackageUsageQuota
	upgrades []*ent.UserUpgradePack
}

func loadPackageUsageHistory(ctx context.Context, tx *ent.Tx, p *ent.UserPackage) (packageUsageHistory, error) {
	history := packageUsageHistory{started: p.StartedAt}
	var err error
	history.terms, err = tx.UserPackageTerm.Query().Where(userpackageterm.UserPackageIDEQ(p.ID)).
		Order(userpackageterm.ByStartsAt(), userpackageterm.ByID()).All(ctx)
	if err != nil {
		return history, err
	}
	history.quotas, err = tx.PackageUsageQuota.Query().Where(packageusagequota.UserPackageIDEQ(p.ID)).
		Order(packageusagequota.ByEffectiveAt()).All(ctx)
	if err != nil {
		return history, err
	}
	history.upgrades, err = tx.UserUpgradePack.Query().Where(userupgradepack.UserPackageIDEQ(p.ID),
		userupgradepack.UserIDEQ(p.UserID)).Order(userupgradepack.ByPurchasedAt()).All(ctx)
	return history, err
}

// quotaAt requires a provable sold term and base snapshot at the logical
// minute. Term gaps cannot be filled by the latest expiration or grant.
func (h packageUsageHistory) quotaAt(at time.Time) (usagepackageminute.State, int64, error) {
	if at.Before(h.started) {
		return usagepackageminute.StateOUTSIDE_TERM, 0, nil
	}
	termCount := 0
	for _, term := range h.terms {
		if at.Before(term.StartsAt) {
			break
		}
		if at.Before(term.EndsAt) && (term.ClosedAt == nil || at.Before(*term.ClosedAt)) {
			termCount++
		}
	}
	if termCount != 1 {
		if termCount == 0 && len(h.terms) != 0 && !at.Before(h.terms[0].StartsAt) {
			return usagepackageminute.StateOUTSIDE_TERM, 0, nil
		}
		return usagepackageminute.StatePENDING, 0, nil
	}
	var base *ent.PackageUsageQuota
	for _, value := range h.quotas {
		if at.Before(value.EffectiveAt) {
			break
		}
		base = value
	}
	if base == nil {
		return usagepackageminute.StatePENDING, 0, nil
	}
	var grants []biz.PackageUpgrade
	for _, row := range h.upgrades {
		if at.Before(row.PurchasedAt) {
			break
		}
		if row.Type == userupgradepack.TypeTRAFFIC {
			grants = append(grants, biz.PackageUpgrade{Type: pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, Quantity: row.Quantity})
		}
	}
	upgrades, err := biz.SumPackageUpgrades(grants)
	if err != nil {
		return "", 0, err
	}
	effective, err := upgrades.ApplyTo(&pb.UserPackageSnapshot{TrafficQuotaBytes: base.BaseBytes})
	return usagepackageminute.StateACCOUNTED, effective.GetTrafficQuotaBytes(), err
}

func recordPackageUsageQuotaTx(ctx context.Context, tx *ent.Tx, packageID uint64, at time.Time, bytes int64) error {
	return tx.PackageUsageQuota.Create().SetUserPackageID(packageID).SetEffectiveAt(at).SetBaseBytes(bytes).
		OnConflictColumns(packageusagequota.FieldUserPackageID, packageusagequota.FieldEffectiveAt).
		Update(func(update *ent.PackageUsageQuotaUpsert) { update.SetBaseBytes(bytes) }).Exec(ctx)
}
