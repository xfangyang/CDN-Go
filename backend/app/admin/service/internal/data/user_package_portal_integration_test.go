//go:build integration

package data

import (
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestM509PostgresRenameOwnedPackage_R_PKG_02(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	const owner = uint32(2101)
	p := f.open(t, owner, time.Hour)
	before, err := f.repo.GetOwned(ctx, owner, p.ID)
	require.NoError(t, err)
	jobs := f.c.Outbox.Query().CountX(ctx)
	changes := f.c.ChangeOutbox.Query().CountX(ctx)

	req := &pb.RenameUserPackageRequest{Id: p.ID, Name: "  TEST ONLY renamed CDN  "}
	_, err = f.repo.RenameOwned(ctx, 2102, req)
	require.EqualValues(t, 404, kerrors.Code(err))
	renamed, err := f.repo.RenameOwned(ctx, owner, req)
	require.NoError(t, err)
	require.Equal(t, "TEST ONLY renamed CDN", renamed.Name)
	require.Equal(t, before.CnameFqdn, renamed.CnameFqdn)
	require.Equal(t, before.DnsStatus, renamed.DnsStatus)
	require.Equal(t, before.ExpiresAt, renamed.ExpiresAt)
	require.Equal(t, before.Snapshot, renamed.Snapshot)
	_, err = f.repo.RenameOwned(ctx, owner, req)
	require.NoError(t, err)
	for _, name := range []string{" ", strings.Repeat("字", 43), "bad\x00name"} {
		_, err = f.repo.RenameOwned(ctx, owner, &pb.RenameUserPackageRequest{Id: p.ID, Name: name})
		require.EqualValues(t, 400, kerrors.Code(err))
	}
	row := f.c.UserPackage.GetX(ctx, p.ID)
	require.Equal(t, renamed.Name, row.Name)
	require.Equal(t, p.DNSEpoch, row.DNSEpoch)
	require.Equal(t, p.Revision+1, row.Revision)
	require.Equal(t, jobs, f.c.Outbox.Query().CountX(ctx))
	require.Equal(t, changes, f.c.ChangeOutbox.Query().CountX(ctx))
}

// U-069 / U-076: paginate real offers and owned rows while keeping the current
// renewal periods and upgraded allowances independent of catalog visibility.
func TestM509PostgresOwnedOffersAndHistory(t *testing.T) {
	f := newM506(t)
	ctx, owner := f.ctx, m506Customer
	pkg := f.open(t, owner, 2*time.Hour)
	other := f.open(t, owner, 2*time.Hour)
	entitlements := f.purchase.entitlements
	alternate := m503AlternatePlan(t, f.m502Fixture)
	createTraffic := func(name string, enabled bool, plans ...uint64) *pb.TrafficPack {
		t.Helper()
		pack, err := entitlements.CreateTrafficPack(ctx, &pb.CreateTrafficPackRequest{Data: &pb.TrafficPack{
			Name: name, Price: "1.000001", TrafficBytes: 1234, ValidDays: 2, Enabled: trans.Ptr(enabled), PlanIds: plans,
		}})
		require.NoError(t, err)
		return pack
	}
	first := createTraffic("TEST ONLY available for every plan", true)
	second := createTraffic("TEST ONLY available for owned plan", true, f.plan.Id)
	createTraffic("TEST ONLY another plan", true, alternate.Id)
	createTraffic("TEST ONLY disabled", false, f.plan.Id)
	upgrade, err := entitlements.CreateUpgradePack(ctx, &pb.CreateUpgradePackRequest{Data: &pb.UpgradePack{
		Name: "TEST ONLY traffic upgrade", Price: "2", Type: pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC,
		Quantity: 512, Enabled: trans.Ptr(true), PlanIds: []uint64{f.plan.Id},
	}})
	require.NoError(t, err)
	req := &pb.ListUserPackagePacksRequest{Id: pkg.ID, Paging: &paging.PagingRequest{
		Page: trans.Ptr(uint32(1)), PageSize: trans.Ptr(uint32(1)),
	}}
	offers, err := entitlements.ListTrafficPackOffers(ctx, owner, req)
	require.NoError(t, err)
	require.Len(t, offers.Items, 1)
	require.Equal(t, first.Id, offers.Items[0].Id)
	require.EqualValues(t, 2, offers.Total)
	req.Paging.Page = trans.Ptr(uint32(2))
	offers, err = entitlements.ListTrafficPackOffers(ctx, owner, req)
	require.NoError(t, err)
	require.Len(t, offers.Items, 1)
	require.Equal(t, second.Id, offers.Items[0].Id)
	require.Equal(t, "1.000001", offers.Items[0].Price)
	require.NotContains(t, protojson.Format(offers), "planIds")
	req.Paging = nil
	upgrades, err := entitlements.ListUpgradePackOffers(ctx, owner, req)
	require.NoError(t, err)
	require.Len(t, upgrades.Items, 1)
	require.Equal(t, upgrade.Id, upgrades.Items[0].Id)
	_, err = entitlements.ListTrafficPackOffers(ctx, m506Other, req)
	require.EqualValues(t, 404, kerrors.Code(err))
	_, err = entitlements.ListPackageOwnedUpgradePacks(ctx, m506Other, req)
	require.EqualValues(t, 404, kerrors.Code(err))
	_, err = f.repo.PurchaseOptions(ctx, m506Other, pkg.ID)
	require.EqualValues(t, 404, kerrors.Code(err))
	_, err = entitlements.ListPackageOwnedTrafficPacks(ctx, owner, &pb.ListUserPackagePacksRequest{Id: pkg.ID, Paging: &paging.PagingRequest{NoPaging: trans.Ptr(true)}})
	require.Error(t, err)
	_, err = entitlements.ListTrafficPackOffers(ctx, owner, &pb.ListUserPackagePacksRequest{Id: pkg.ID, Paging: &paging.PagingRequest{PageSize: trans.Ptr(uint32(101))}})
	require.Error(t, err)

	f.credit(t, owner, "10")
	f.buy(t, owner, &pb.PackagePurchaseSelection{
		UserPackageId: pkg.ID, Category: pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, PackId: upgrade.Id,
	})
	receipt := f.buy(t, owner, &pb.PackagePurchaseSelection{
		UserPackageId: pkg.ID, Category: pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK, PackId: second.Id,
	})
	owned, err := entitlements.ListPackageOwnedTrafficPacks(ctx, owner, req)
	require.NoError(t, err)
	require.Len(t, owned.Items, 1)
	require.Equal(t, receipt.EntitlementId, owned.Items[0].Id)
	require.Equal(t, receipt.Order.Id, owned.Items[0].OrderId)
	require.EqualValues(t, 1234, owned.Items[0].RemainingBytes)
	require.NotContains(t, protojson.Format(owned), "userId")
	empty, err := entitlements.ListPackageOwnedTrafficPacks(ctx, owner, &pb.ListUserPackagePacksRequest{Id: other.ID})
	require.NoError(t, err)
	require.Empty(t, empty.Items)
	ownedUpgrades, err := entitlements.ListPackageOwnedUpgradePacks(ctx, owner, req)
	require.NoError(t, err)
	require.Len(t, ownedUpgrades.Items, 1)
	require.Equal(t, pkg.ExpiresAt, ownedUpgrades.Items[0].ExpiresAt.AsTime())

	require.NoError(t, f.c.PackageGroup.UpdateOneID(f.plan.GetGroupId()).SetVisible(false).Exec(ctx))
	options, err := f.repo.PurchaseOptions(ctx, owner, pkg.ID)
	require.NoError(t, err)
	require.Equal(t, []pb.PackageBillingPeriod{
		pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR,
	}, options.RenewalPeriods)
	require.Equal(t, biz.PackageNextMonthStart(f.dns.now, f.repo.zone), options.NextResetAt.AsTime())
	require.EqualValues(t, 9007199254740993+512, options.EffectiveSnapshot.TrafficQuotaBytes)
	f.dns.now = pkg.ExpiresAt
	offers, err = entitlements.ListTrafficPackOffers(ctx, owner, req)
	require.NoError(t, err)
	require.Empty(t, offers.Items)
	options, err = f.repo.PurchaseOptions(ctx, owner, pkg.ID)
	require.NoError(t, err)
	require.EqualValues(t, 9007199254740993, options.EffectiveSnapshot.TrafficQuotaBytes)
	f.dns.now = owned.Items[0].ExpiresAt.AsTime()
	owned, err = entitlements.ListPackageOwnedTrafficPacks(ctx, owner, req)
	require.NoError(t, err)
	require.Len(t, owned.Items, 1)
	require.Zero(t, owned.Items[0].RemainingBytes)
	require.EqualValues(t, 1234, f.c.UserTrafficPack.GetX(ctx, receipt.EntitlementId).RemainingBytes)
}
