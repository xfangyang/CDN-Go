//go:build integration

package data

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageusageadjustment"
	"cdn-go/app/admin/service/internal/data/ent/usagepackageminute"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

type m507BillingFixture struct {
	*m506Fixture
	packageID uint64
}

func newM507BillingFixture(t *testing.T, start time.Time) *m507BillingFixture {
	t.Helper()
	f := newM506(t)
	f.dns.now = start
	require.NoError(t, f.c.CDNSetting.Create().SetSection("site").SetKey("default").
		SetValueJSON(map[string]any{"timeZone": "Asia/Shanghai"}).Exec(f.ctx))
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetTrafficQuotaBytes(100).Exec(f.ctx))
	opened, err := f.purchase.Assign(f.ctx, f.admin, &pb.AdminAssignPackageRequest{
		UserId: uint64(m506Customer), PlanId: f.plan.Id, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER,
	})
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_ADMIN, opened.Term.Source)
	require.Equal(t, start, opened.Term.StartsAt.AsTime())
	require.EqualValues(t, 100, opened.Package.Package.Snapshot.TrafficQuotaBytes)
	return &m507BillingFixture{m506Fixture: f, packageID: opened.Term.UserPackageId}
}

func (f *m507BillingFixture) buyTraffic(t *testing.T, bytes int64, days uint32) *ent.UserTrafficPack {
	t.Helper()
	f.credit(t, m506Customer, "10")
	product := m503Traffic(t, f.purchase.entitlements, f.ctx, "TEST-ONLY M507 traffic", bytes, days, f.plan.Id)
	bought := f.buy(t, m506Customer, &pb.PackagePurchaseSelection{
		Category: pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK, UserPackageId: f.packageID, PackId: product.Id,
	})
	return f.c.UserTrafficPack.GetX(f.ctx, bought.EntitlementId)
}

func (f *m507BillingFixture) writeUsage(t *testing.T, packageID, siteID uint64, minute time.Time, bodyBytes int64) {
	t.Helper()
	require.NoError(t, f.dns.repo.Nodes.transaction(f.ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, err := tx.Client().ExecContext(ctx, `
			INSERT INTO cdn_usage_minute (node_id, resource_type, resource_id, minute, user_id,
				user_package_id, requests, body_bytes_out, bytes_out)
			VALUES ($1, 'site', $2, $3, $4, $5, 1, $6, $7)
			ON CONFLICT (node_id, resource_type, resource_id, minute) DO UPDATE SET
				body_bytes_out = EXCLUDED.body_bytes_out, bytes_out = EXCLUDED.bytes_out`,
			f.nodes[0].ID, siteID, minute, uint64(m506Customer), packageID, bodyBytes, bodyBytes+17)
		if err != nil {
			return err
		}
		return markPackageUsageDirtyTx(ctx, tx, packageID, minute)
	}))
}

func (f *m507BillingFixture) sweepUsage(t *testing.T) {
	t.Helper()
	require.NoError(t, f.repo.SweepPackageUsage(f.ctx))
}

func (f *m507BillingFixture) adjustUsage(t *testing.T, target int64, reason string) {
	t.Helper()
	current := f.c.UserPackage.GetX(f.ctx, f.packageID)
	adjusted, err := f.repo.AdjustUsage(f.ctx, &pb.AdjustUserPackageUsageRequest{
		Id: current.ID, Revision: current.Revision, TargetUsedBytes: &target, Reason: reason,
	}, f.admin)
	require.NoError(t, err)
	require.Equal(t, target, adjusted.Package.UsedBytes)
}

func (f *m507BillingFixture) requireAudit(t *testing.T, at, month time.Time, before, target int64, reason string) {
	t.Helper()
	audit := f.c.PackageUsageAdjustment.Query().Where(packageusageadjustment.UserPackageIDEQ(f.packageID)).OnlyX(f.ctx)
	require.EqualValues(t, f.admin, audit.ActorID)
	require.EqualValues(t, before, audit.PreviousBytes)
	require.EqualValues(t, target, audit.TargetBytes)
	require.EqualValues(t, target-before, audit.DeltaBytes)
	require.Equal(t, month, audit.MonthStart.UTC())
	require.Equal(t, at, audit.OccurredAt.UTC())
	require.Equal(t, reason, audit.Reason)
}

func (f *m507BillingFixture) ledger(packageID uint64, minute time.Time) *ent.UsagePackageMinute {
	return f.c.UsagePackageMinute.Query().Where(
		usagepackageminute.UserPackageIDEQ(packageID), usagepackageminute.MinuteEQ(minute)).OnlyX(f.ctx)
}

type m507MinuteAmounts struct {
	body, poolDebit, uncovered     int64
	monthRaw, monthUsed, monthPool int64
}

func (f *m507BillingFixture) requireAccounted(t *testing.T, minute time.Time, want m507MinuteAmounts, wantPacks ...biz.TrafficPackDebit) {
	t.Helper()
	row := f.ledger(f.packageID, minute)
	require.Equal(t, "ACCOUNTED", string(row.State))
	require.Equal(t, want, m507MinuteAmounts{
		body: row.BodyBytes, poolDebit: row.PoolDebit, uncovered: row.UncoveredBytes,
		monthRaw: row.MonthRawBytes, monthUsed: row.MonthUsedBytes, monthPool: row.MonthPoolBytes,
	})
	var packs []biz.TrafficPackDebit
	require.NoError(t, json.Unmarshal(row.PackDebits, &packs))
	require.ElementsMatch(t, wantPacks, packs)
}

func (f *m507BillingFixture) requireUsage(t *testing.T, used int64, reasons ...string) *ent.UserPackage {
	t.Helper()
	row := f.c.UserPackage.GetX(f.ctx, f.packageID)
	require.Equal(t, used, row.UsedBytes)
	require.ElementsMatch(t, reasons, row.DisableReasons)
	return row
}

// R-PKG-10/14: the normal checkout transaction restores service when new
// capacity is available, and the stop flag governs only its own reason.
func TestM507PostgresAllowancePurchaseAndStopFlag(t *testing.T) {
	start := time.Date(time.Now().UTC().Year()+1, time.January, 16, 10, 0, 0, 0, time.UTC)
	f := newM507BillingFixture(t, start)
	const site uint64 = 507040
	require.NoError(t, f.c.UserPackage.UpdateOneID(f.packageID).SetDisableReasons([]string{"ARREARS"}).Exec(f.ctx))
	f.dns.now = start.Add(2 * time.Minute)
	f.writeUsage(t, f.packageID, site, start.Add(time.Minute), 100)
	f.sweepUsage(t)
	f.requireUsage(t, 100, "ARREARS", "TRAFFIC_EXHAUSTED")
	pack := f.buyTraffic(t, 30, 1)
	f.requireUsage(t, 100, "ARREARS")

	f.dns.now = start.Add(4 * time.Minute)
	f.writeUsage(t, f.packageID, site, start.Add(3*time.Minute), 30)
	f.sweepUsage(t)
	f.requireUsage(t, 130, "ARREARS", "TRAFFIC_EXHAUSTED")
	require.Zero(t, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)

	upgrade, err := f.purchase.entitlements.CreateUpgradePack(f.ctx, &pb.CreateUpgradePackRequest{Data: &pb.UpgradePack{
		Name: "TEST-ONLY M507 monthly upgrade", Price: "2", Type: pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, Quantity: 20,
		PlanIds: []uint64{f.plan.Id}, Enabled: trans.Ptr(true),
	}})
	require.NoError(t, err)
	require.NotZero(t, f.buy(t, m506Customer, &pb.PackagePurchaseSelection{
		Category: pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, UserPackageId: f.packageID, PackId: upgrade.Id,
	}).EntitlementId)
	f.requireUsage(t, 130, "ARREARS")

	require.NoError(t, f.c.UserPackage.UpdateOneID(f.packageID).SetStopOnExhausted(false).Exec(f.ctx))
	f.dns.now = start.Add(6 * time.Minute)
	f.writeUsage(t, f.packageID, site, start.Add(5*time.Minute), 21)
	f.sweepUsage(t)
	f.requireUsage(t, 151, "ARREARS")
	f.requireAccounted(t, start.Add(5*time.Minute), m507MinuteAmounts{body: 21, poolDebit: 20, uncovered: 1, monthRaw: 151, monthUsed: 151, monthPool: 120})
}

// R-PKG-08/09, R-USE-01, U-077/U-078/U-080: raw reports use billable bytes,
// adjustments release only the monthly pool, and revisions apply pack deltas.
func TestM507PostgresFixedAdjustmentAndLateReplay(t *testing.T) {
	start := time.Date(time.Now().UTC().Year()+1, time.January, 15, 10, 0, 0, 0, time.UTC)
	f := newM507BillingFixture(t, start)
	pack := f.buyTraffic(t, 90, 3)
	first, second := start.Add(time.Minute), start.Add(3*time.Minute)
	adjustAt := start.Add(2*time.Minute + 15*time.Second)
	f.dns.now = adjustAt
	f.writeUsage(t, f.packageID, 101, first, 120)
	f.writeUsage(t, f.packageID, 102, first, 20)
	f.sweepUsage(t)
	f.requireAccounted(t, first, m507MinuteAmounts{body: 140, poolDebit: 100, monthRaw: 140, monthUsed: 140, monthPool: 100}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 40})
	f.requireUsage(t, 140)
	require.EqualValues(t, 50, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)

	const reason = "TEST-ONLY M507 correct monthly occupancy"
	f.adjustUsage(t, 80, reason)
	f.requireUsage(t, 80)
	require.EqualValues(t, 50, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)
	month := time.Date(start.Year()-1, time.December, 31, 16, 0, 0, 0, time.UTC)
	f.requireAudit(t, adjustAt, month, 140, 80, reason)

	f.dns.now = start.Add(4 * time.Minute)
	f.writeUsage(t, f.packageID, 101, second, 65)
	f.sweepUsage(t)
	secondAmounts := m507MinuteAmounts{body: 65, poolDebit: 60, monthRaw: 205, monthUsed: 145, monthPool: 100}
	secondPack := biz.TrafficPackDebit{PackID: pack.ID, Bytes: 5}
	f.requireAccounted(t, second, secondAmounts, secondPack)
	f.requireUsage(t, 145)
	require.EqualValues(t, 45, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)

	f.writeUsage(t, f.packageID, 101, second, 65)
	f.sweepUsage(t)
	f.requireAccounted(t, second, secondAmounts, secondPack)
	require.EqualValues(t, 45, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)
	require.Equal(t, 2, f.c.UsagePackageMinute.Query().Where(usagepackageminute.UserPackageIDEQ(f.packageID)).CountX(f.ctx))

	f.writeUsage(t, f.packageID, 101, second, 65)
	require.Equal(t, second, f.c.PackageUsageDirty.GetX(f.ctx, f.packageID).Minute.UTC())
	f.writeUsage(t, f.packageID, 101, first, 90)
	require.Equal(t, first, f.c.PackageUsageDirty.GetX(f.ctx, f.packageID).Minute.UTC())
	f.sweepUsage(t)
	_, err := f.c.PackageUsageDirty.Get(f.ctx, f.packageID)
	require.True(t, ent.IsNotFound(err), "%v", err)
	f.requireAccounted(t, first, m507MinuteAmounts{body: 110, poolDebit: 100, monthRaw: 110, monthUsed: 110, monthPool: 100}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 10})
	secondAmounts.monthRaw, secondAmounts.monthUsed = 175, 115
	f.requireAccounted(t, second, secondAmounts, secondPack)
	f.requireUsage(t, 115)
	require.EqualValues(t, 75, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)
	f.requireAudit(t, adjustAt, month, 140, 80, reason)

	target := int64(200)
	current := f.c.UserPackage.GetX(f.ctx, f.packageID)
	_, err = f.repo.AdjustUsage(f.ctx, &pb.AdjustUserPackageUsageRequest{
		Id: current.ID, Revision: current.Revision, TargetUsedBytes: &target, Reason: strings.Repeat("核", 513),
	}, f.admin)
	require.ErrorContains(t, err, "USER_PACKAGE_INVALID_REQUEST")
	f.adjustUsage(t, target, strings.Repeat("核", 512))
	f.requireUsage(t, 200)
	require.EqualValues(t, 75, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)
}

// U-078/U-080 and R-PKG-10: an adjustment stays at its original time and any
// excess release has no effect on later usage or independent stop reasons.
func TestM507PostgresAdjustmentZeroFloorAndStopReasons(t *testing.T) {
	start := time.Date(time.Now().UTC().Year()+1, time.January, 15, 10, 0, 0, 0, time.UTC)
	f := newM507BillingFixture(t, start)
	require.NoError(t, f.c.UserPackage.UpdateOneID(f.packageID).
		SetDisableReasons([]string{"ADMIN", "ARREARS"}).SetStatus(userpackage.StatusDISABLED).Exec(f.ctx))
	early, late := start.Add(time.Minute), start.Add(3*time.Minute)
	adjustAt := start.Add(2 * time.Minute)
	f.dns.now = adjustAt
	f.writeUsage(t, f.packageID, 101, early, 100)
	f.sweepUsage(t)
	f.requireUsage(t, 100, "ADMIN", "ARREARS", "TRAFFIC_EXHAUSTED")

	const reason = "TEST-ONLY M507 reset occupied bytes"
	f.adjustUsage(t, 0, reason)
	require.Equal(t, userpackage.StatusDISABLED, f.requireUsage(t, 0, "ADMIN", "ARREARS").Status)
	month := time.Date(start.Year()-1, time.December, 31, 16, 0, 0, 0, time.UTC)
	f.requireAudit(t, adjustAt, month, 100, 0, reason)

	f.dns.now = start.Add(4 * time.Minute)
	f.writeUsage(t, f.packageID, 101, late, 90)
	f.writeUsage(t, f.packageID, 101, early, 20)
	f.sweepUsage(t)
	f.requireAccounted(t, early, m507MinuteAmounts{body: 20, poolDebit: 20, monthRaw: 20, monthUsed: 20, monthPool: 20})
	f.requireAccounted(t, late, m507MinuteAmounts{body: 90, poolDebit: 90, monthRaw: 110, monthUsed: 90, monthPool: 90})
	require.Equal(t, userpackage.StatusDISABLED, f.requireUsage(t, 90, "ADMIN", "ARREARS").Status)
	f.requireAudit(t, adjustAt, month, 100, 0, reason)
}

// R-PKG-07/09/10 and U-077: reset at local midnight, retain the historical
// debit record, and exclude expired packs from allocation and stop decisions.
func TestM507PostgresUsageMonthBoundaryAndExpiredPack(t *testing.T) {
	year := time.Now().UTC().Year() + 1
	boundary := time.Date(year, time.January, 31, 16, 0, 0, 0, time.UTC) // February 1 in Asia/Shanghai.
	start := boundary.Add(-10 * time.Minute)
	f := newM507BillingFixture(t, start)
	pack := f.buyTraffic(t, 40, 1)
	oldMinute := boundary.Add(-2 * time.Minute)
	f.dns.now = boundary.Add(-30 * time.Second)
	f.writeUsage(t, f.packageID, 101, oldMinute, 140)
	f.sweepUsage(t)
	f.requireAccounted(t, oldMinute, m507MinuteAmounts{body: 140, poolDebit: 100, monthRaw: 140, monthUsed: 140, monthPool: 100}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 40})
	f.requireUsage(t, 140, "TRAFFIC_EXHAUSTED")
	require.Zero(t, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)

	f.dns.now = boundary
	f.sweepUsage(t)
	current := f.requireUsage(t, 0)
	require.Equal(t, userpackage.StatusACTIVE, current.Status)
	require.Equal(t, boundary, current.CurrentMonthStart.UTC())
	require.EqualValues(t, 40, pack.TrafficBytes)
	require.Zero(t, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes, "month reset preserves the earlier pack debit")

	newMinute := pack.ExpiresAt.UTC().Add(time.Minute)
	f.dns.now = newMinute.Add(time.Minute)
	f.writeUsage(t, f.packageID, 101, newMinute, 105)
	f.sweepUsage(t)
	newAmounts := m507MinuteAmounts{body: 105, poolDebit: 100, uncovered: 5, monthRaw: 105, monthUsed: 105, monthPool: 100}
	f.requireAccounted(t, newMinute, newAmounts)
	f.requireUsage(t, 105, "TRAFFIC_EXHAUSTED")

	f.writeUsage(t, f.packageID, 101, oldMinute, 115)
	f.sweepUsage(t)
	f.requireAccounted(t, oldMinute, m507MinuteAmounts{body: 115, poolDebit: 100, monthRaw: 115, monthUsed: 115, monthPool: 100}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 15})
	require.EqualValues(t, 25, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes, "historical correction restores only the prior debit difference")
	f.requireAccounted(t, newMinute, newAmounts)
	require.Equal(t, boundary, f.requireUsage(t, 105, "TRAFFIC_EXHAUSTED").CurrentMonthStart.UTC())

	beforeStart := start.Add(-time.Minute)
	f.writeUsage(t, f.packageID, 101, beforeStart, 300)
	f.sweepUsage(t)
	outside := f.ledger(f.packageID, beforeStart)
	require.Equal(t, "OUTSIDE_TERM", string(outside.State))
	require.EqualValues(t, 300, outside.BodyBytes)
	require.Zero(t, outside.PoolDebit)
	f.requireUsage(t, 105, "TRAFFIC_EXHAUSTED")

	legacy := f.open(t, m506Customer, 48*time.Hour) // OpenTx predates the persisted paid/admin term.
	legacyMinute := f.dns.now.UTC().Truncate(time.Minute)
	f.dns.now = legacyMinute.Add(time.Minute)
	f.writeUsage(t, legacy.ID, 102, legacyMinute, 300)
	f.sweepUsage(t)
	pending := f.ledger(legacy.ID, legacyMinute)
	require.Equal(t, "PENDING", string(pending.State))
	require.EqualValues(t, 300, pending.BodyBytes)
	require.Zero(t, pending.PoolDebit)
	require.Zero(t, f.c.UserPackage.GetX(f.ctx, legacy.ID).UsedBytes)
}
