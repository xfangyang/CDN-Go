//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/packageusagedirty"
	"cdn-go/app/admin/service/internal/data/ent/usagepackageminute"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	"github.com/stretchr/testify/require"
)

// U-086: a pending or corrected pre-deletion minute can alter the historical
// ledger and pack allocations, while a crossing minute remains raw telemetry.
func TestM510PostgresDeletedPackageUsageReplay_U086(t *testing.T) {
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
	}{
		{"minute-end-equality", 3 * time.Minute},
		{"fractional-second-before-next-minute", 4*time.Minute - 100*time.Nanosecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Date(2027, time.January, 16, 10, 0, 0, 0, time.UTC)
			f := newM507BillingFixture(t, start)
			pack := f.buyTraffic(t, 50, 2)
			ctx := f.ctx
			const site uint64 = 510086
			first := start.Add(time.Minute)
			last := first.Add(time.Minute)
			crossing := last.Add(time.Minute)
			later := crossing.Add(time.Minute)
			f.dns.now = start.Add(tc.elapsed)
			f.writeUsage(t, f.packageID, site, first, 120)
			require.Equal(t, first, f.c.PackageUsageDirty.GetX(ctx, f.packageID).Minute.UTC())

			pkg := f.c.UserPackage.GetX(ctx, f.packageID)
			deleted, err := NewPackageDeleteRepo(f.repo, nil).Delete(ctx, biz.PackageDeleteRequest{
				ID: pkg.ID, Revision: pkg.Revision, Mode: biz.PackageDeleteOnly,
			}, f.admin)
			require.NoError(t, err)
			require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_DELETED, deleted.GetPackage().GetStatus())
			tombstone := f.c.UserPackage.GetX(ctx, f.packageID)
			require.NotNil(t, tombstone.DeletedAt)
			require.Equal(t, f.dns.now.UTC().Truncate(time.Microsecond), tombstone.DeletedAt.UTC())

			dnsAndBusinessTasks := f.c.Outbox.Query().CountX(ctx)
			configIntents := f.c.ChangeOutbox.Query().CountX(ctx)
			orders := f.c.Order.Query().CountX(ctx)
			balance := f.c.BalanceTxn.Query().CountX(ctx)
			terms := f.c.UserPackageTerm.Query().CountX(ctx)
			f.dns.now = start.Add(7 * time.Minute)
			f.writeUsage(t, f.packageID, site, last, 25)
			f.writeUsage(t, f.packageID, site, crossing, 350)
			f.writeUsage(t, f.packageID, site, later, 400)
			f.sweepUsage(t)
			require.EqualValues(t, 5, f.c.UserTrafficPack.GetX(ctx, pack.ID).RemainingBytes)
			f.requireAccounted(t, first, m507MinuteAmounts{
				body: 120, poolDebit: 100, monthRaw: 120, monthUsed: 120, monthPool: 100,
			}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 20})
			f.requireAccounted(t, last, m507MinuteAmounts{
				body: 25, monthRaw: 145, monthUsed: 145, monthPool: 100,
			}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 25})

			f.writeUsage(t, f.packageID, site, first, 90)
			f.sweepUsage(t)
			f.sweepUsage(t)
			f.requireAccounted(t, first, m507MinuteAmounts{
				body: 90, poolDebit: 90, monthRaw: 90, monthUsed: 90, monthPool: 90,
			})
			f.requireAccounted(t, last, m507MinuteAmounts{
				body: 25, poolDebit: 10, monthRaw: 115, monthUsed: 115, monthPool: 100,
			}, biz.TrafficPackDebit{PackID: pack.ID, Bytes: 15})
			require.EqualValues(t, 35, f.c.UserTrafficPack.GetX(ctx, pack.ID).RemainingBytes)

			f.writeUsage(t, f.packageID, site, crossing, 351)
			require.False(t, f.c.PackageUsageDirty.Query().Where(packageusagedirty.IDEQ(f.packageID)).ExistX(ctx))
			require.Equal(t, 2, f.c.UsagePackageMinute.Query().Where(usagepackageminute.UserPackageIDEQ(f.packageID)).CountX(ctx))
			rows, err := f.c.QueryContext(ctx, `
				SELECT body_bytes_out FROM cdn_usage_minute
				WHERE user_package_id = $1 AND resource_id = $2 AND minute >= $3
				ORDER BY minute`, f.packageID, site, crossing)
			require.NoError(t, err)
			defer func() { require.NoError(t, rows.Close()) }()
			var raw []int64
			for rows.Next() {
				var value int64
				require.NoError(t, rows.Scan(&value))
				raw = append(raw, value)
			}
			require.NoError(t, rows.Err())
			require.Equal(t, []int64{351, 400}, raw)

			stillDeleted := f.c.UserPackage.GetX(ctx, f.packageID)
			require.Equal(t, userpackage.StatusDELETED, stillDeleted.Status)
			require.Equal(t, tombstone.Revision, stillDeleted.Revision)
			require.Equal(t, tombstone.DNSEpoch, stillDeleted.DNSEpoch)
			require.Equal(t, tombstone.DisableReasons, stillDeleted.DisableReasons)
			require.Equal(t, dnsAndBusinessTasks, f.c.Outbox.Query().CountX(ctx))
			require.Equal(t, configIntents, f.c.ChangeOutbox.Query().CountX(ctx))
			require.Equal(t, orders, f.c.Order.Query().CountX(ctx))
			require.Equal(t, balance, f.c.BalanceTxn.Query().CountX(ctx))
			require.Equal(t, terms, f.c.UserPackageTerm.Query().CountX(ctx))
		})
	}
}
