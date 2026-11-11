//go:build integration

package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func m503AlternatePlan(t *testing.T, f *m502Fixture) *pb.PackagePlan {
	t.Helper()
	req := m501Plan(f.m403Fixture, f.plan.GetGroupId())
	req.Data.Name = trans.Ptr("FAKE M503 alternate plan")
	req.Data.SaleScope = trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC)
	plan, err := f.catalog.CreatePlan(f.dns.ctx, req)
	require.NoError(t, err)
	return plan
}

func m503Upgrade(t *testing.T, r *PackageEntitlementsRepo, ctx context.Context, kind pb.UpgradePackType, quantity int64, plans ...uint64) *pb.UpgradePack {
	t.Helper()
	p, err := r.CreateUpgradePack(ctx, &pb.CreateUpgradePackRequest{Data: &pb.UpgradePack{
		Name: "FAKE M503 upgrade", Price: "99999999999999.000001", Type: kind, Quantity: quantity,
		PlanIds: plans, Enabled: trans.Ptr(true),
	}})
	require.NoError(t, err)
	return p
}

func m503Traffic(t *testing.T, r *PackageEntitlementsRepo, ctx context.Context, name string, amount int64, days uint32, plans ...uint64) *pb.TrafficPack {
	t.Helper()
	p, err := r.CreateTrafficPack(ctx, &pb.CreateTrafficPackRequest{Data: &pb.TrafficPack{
		Name: name, Price: "3.24", TrafficBytes: amount, ValidDays: days,
		PlanIds: plans, Enabled: trans.Ptr(true),
	}})
	require.NoError(t, err)
	return p
}

func m503GrantUpgrade(r *PackageEntitlementsRepo, ctx context.Context, owner uint32, packageID, productID, orderID uint64) (sold *ent.UserUpgradePack, err error) {
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		prepared, e := r.PrepareUpgradePackTx(ctx, tx, EntitlementPurchase{owner, packageID, productID})
		if e != nil {
			return e
		}
		sold, e = r.GrantUpgradePackTx(ctx, tx, prepared, orderID)
		return e
	})
	return sold, err
}

func m503GrantTraffic(r *PackageEntitlementsRepo, ctx context.Context, owner uint32, packageID, productID, orderID uint64) (sold *ent.UserTrafficPack, err error) {
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		prepared, e := r.PrepareTrafficPackTx(ctx, tx, EntitlementPurchase{owner, packageID, productID})
		if e != nil {
			return e
		}
		sold, e = r.GrantTrafficPackTx(ctx, tx, prepared, orderID)
		return e
	})
	return sold, err
}

func m503Quota(t *testing.T, r *PackageEntitlementsRepo, ctx context.Context, owner uint32, packageID uint64) (quota biz.PackageUpgradeQuota) {
	t.Helper()
	require.NoError(t, r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		quota, err = r.UpgradeQuotaTx(ctx, tx, owner, packageID)
		return err
	}))
	return quota
}

func m503Charge(t *testing.T, r *PackageEntitlementsRepo, ctx context.Context, input PackageTrafficCharge) (result biz.PackageTrafficAllocation) {
	t.Helper()
	require.NoError(t, r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		result, err = r.ConsumePackageTrafficTx(ctx, tx, input)
		return err
	}))
	return result
}

func TestM503PostgresCatalogAndOwnership(t *testing.T) {
	// §8.5, R-PKG-14 and U-069: catalog applicability, sold snapshots and user boundaries.
	f := newM502(t)
	ctx := f.dns.ctx
	r := NewPackageEntitlementsRepo(f.dns.repo.Nodes)
	pkg := f.open(t, 2101, 72*time.Hour)
	other := f.open(t, 2102, 72*time.Hour)
	alternate := m503AlternatePlan(t, f)

	_, err := r.CreateTrafficPack(ctx, &pb.CreateTrafficPackRequest{Data: &pb.TrafficPack{
		Name: "FAKE M503 missing plan", Price: "0", ValidDays: 7, TrafficBytes: 100, PlanIds: []uint64{math.MaxInt64},
	}})
	require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidPlan(err), "%v", err)

	incompatible := m503Upgrade(t, r, ctx, pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, 4, alternate.Id)
	_, err = m503GrantUpgrade(r, ctx, 2101, pkg.ID, incompatible.Id, 11)
	require.True(t, pb.IsPackageEntitlementsErrorReasonNotApplicable(err), "%v", err)
	upgrade := m503Upgrade(t, r, ctx, pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, 9007199254740993, f.plan.Id)
	traffic := m503Traffic(t, r, ctx, "FAKE M503 traffic", 9007199254740993, 30, f.plan.Id)
	_, err = m503GrantTraffic(r, ctx, 2102, pkg.ID, traffic.Id, 12)
	require.EqualValues(t, 404, kerrors.Code(err))

	var grant *ent.UserUpgradePack
	require.NoError(t, r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		prepared, err := r.PrepareUpgradePackTx(ctx, tx, EntitlementPurchase{2101, pkg.ID, upgrade.Id})
		if err != nil {
			return err
		}
		require.Equal(t, "99999999999999.000001", prepared.Price().String())
		grant, err = r.GrantUpgradePackTx(ctx, tx, prepared, 13)
		return err
	}))
	balance, err := m503GrantTraffic(r, ctx, 2102, other.ID, traffic.Id, 14)
	require.NoError(t, err)

	updated, err := r.UpdateUpgradePack(ctx, &pb.UpdateUpgradePackRequest{
		Id: upgrade.Id, Revision: upgrade.Revision,
		Data:       &pb.UpgradePack{Name: "FAKE M503 renamed", Quantity: 1},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "quantity", "plan_ids"}},
	})
	require.NoError(t, err)
	require.Empty(t, updated.PlanIds, "clearing the list permits any plan on future purchases")
	require.EqualValues(t, 1, updated.Quantity)
	require.Equal(t, upgrade.Price, updated.Price)
	_, err = r.SetUpgradePackEnabled(ctx, &pb.ChangeUpgradePackStatusRequest{Id: upgrade.Id, Revision: upgrade.Revision}, false)
	require.True(t, pb.IsPackageEntitlementsErrorReasonConflictRevision(err), "%v", err)
	stopped, err := r.SetUpgradePackEnabled(ctx, &pb.ChangeUpgradePackStatusRequest{Id: upgrade.Id, Revision: updated.Revision}, false)
	require.NoError(t, err)
	require.False(t, stopped.GetEnabled())
	_, err = m503GrantUpgrade(r, ctx, 2101, pkg.ID, upgrade.Id, 15)
	require.True(t, pb.IsPackageEntitlementsErrorReasonNotApplicable(err), "%v", err)

	changedTraffic, err := r.UpdateTrafficPack(ctx, &pb.UpdateTrafficPackRequest{
		Id: traffic.Id, Revision: traffic.Revision,
		Data:       &pb.TrafficPack{Name: "FAKE M503 future traffic", ValidDays: 1, TrafficBytes: 50},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "valid_days", "traffic_bytes"}},
	})
	require.NoError(t, err)
	_, err = r.SetTrafficPackEnabled(ctx, &pb.ChangeTrafficPackStatusRequest{Id: traffic.Id, Revision: changedTraffic.Revision}, false)
	require.NoError(t, err)

	query := &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: fmt.Sprintf(`{"userId":"%d"}`, pkg.UserID)}}
	sold, err := r.ListSoldUpgradePacks(ctx, query)
	require.NoError(t, err)
	require.EqualValues(t, 1, sold.Total)
	require.Len(t, sold.Items, 1)
	item := sold.Items[0]
	require.Equal(t, grant.ID, item.Id)
	require.Equal(t, pkg.ID, item.UserPackageId)
	require.Equal(t, upgrade.Name, item.Name)
	require.Equal(t, upgrade.Quantity, item.Quantity)
	require.True(t, item.ExpiresAt.AsTime().Equal(pkg.ExpiresAt))

	packQuery := &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: fmt.Sprintf(`{"userPackageId":"%d"}`, other.ID)}}
	soldTraffic, err := r.ListSoldTrafficPacks(ctx, packQuery)
	require.NoError(t, err)
	require.EqualValues(t, 1, soldTraffic.Total)
	require.Len(t, soldTraffic.Items, 1)
	require.Equal(t, traffic.Name, soldTraffic.Items[0].Name)
	require.Equal(t, balance.TrafficBytes, soldTraffic.Items[0].RemainingBytes)
	require.True(t, balance.ExpiresAt.Equal(soldTraffic.Items[0].ExpiresAt.AsTime()))

	upgrades, total, _, err := r.ListOwnedUpgradePacks(ctx, 2102, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, upgrades)
	upgrades, total, _, err = r.ListOwnedUpgradePacks(ctx, 2101, &paging.PagingRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, grant.ID, upgrades[0].ID)
	balances, total, mask, err := r.ListOwnedTrafficPacks(ctx, 2102, &paging.PagingRequest{
		FilteringType: packQuery.FilteringType, FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"id", "remainingBytes"}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, balance.ID, balances[0].ID)
	require.Equal(t, []string{"id", "remaining_bytes"}, mask.GetPaths())
	balances, total, _, err = r.ListOwnedTrafficPacks(ctx, 2101, packQuery)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, balances)
	_, _, _, err = r.ListOwnedUpgradePacks(ctx, 2102, query)
	require.EqualValues(t, 400, kerrors.Code(err))
	_, _, _, err = r.ListOwnedTrafficPacks(ctx, 2102, &paging.PagingRequest{NoPaging: trans.Ptr(true)})
	require.EqualValues(t, 400, kerrors.Code(err))

	catalog, err := r.ListTrafficPacks(ctx, &paging.PagingRequest{
		FilteringType: &paging.PagingRequest_Query{Query: `{"name__contains":"future"}`},
		FieldMask:     &fieldmaskpb.FieldMask{Paths: []string{"id", "name"}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, catalog.Total)
	require.Len(t, catalog.Items, 1)
	require.Equal(t, traffic.Id, catalog.Items[0].Id)
	require.Equal(t, changedTraffic.Name, catalog.Items[0].Name)
	require.Empty(t, catalog.Items[0].Price)
	_, err = r.ListUpgradePacks(ctx, &paging.PagingRequest{OrderBy: trans.Ptr("plan_ids")})
	require.EqualValues(t, 400, kerrors.Code(err))
}

func TestM503PostgresTermAndTrafficOrder(t *testing.T) {
	// R-PKG-07/09/14 and U-069: use the same locked instance across a month and expired renewal.
	f := newM502(t)
	ctx := f.dns.ctx
	r := NewPackageEntitlementsRepo(f.dns.repo.Nodes)
	start := time.Date(2026, time.November, 30, 15, 45, 0, 0, time.UTC)
	f.dns.now = start
	pkg := f.open(t, 2101, 45*time.Minute)
	sibling := f.open(t, 2101, 72*time.Hour)
	trafficType := pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC
	for i, upgrade := range []struct {
		kind     pb.UpgradePackType
		quantity int64
	}{
		{trafficType, 20},
		{trafficType, 15},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC, 1},
	} {
		product := m503Upgrade(t, r, ctx, upgrade.kind, upgrade.quantity, f.plan.Id)
		_, err := m503GrantUpgrade(r, ctx, 2101, pkg.ID, product.Id, uint64(31+i))
		require.NoError(t, err)
	}
	wantQuota := biz.PackageUpgradeQuota{TrafficBytes: 35, CustomCCAllowed: true}
	require.Equal(t, wantQuota, m503Quota(t, r, ctx, 2101, pkg.ID))
	require.Zero(t, m503Quota(t, r, ctx, 2101, sibling.ID))
	require.JSONEq(t, `{"traffic_quota_bytes":35,"custom_cc_allowed":true}`, string(f.c.UserPackage.GetX(ctx, pkg.ID).ExtraQuotaJSON))

	var grants []*ent.UserTrafficPack
	for i, spec := range []struct {
		name   string
		amount int64
		days   uint32
	}{
		{"FAKE M503 earliest", 40, 1},
		{"FAKE M503 tied", 20, 1},
		{"FAKE M503 later", 60, 2},
	} {
		product := m503Traffic(t, r, ctx, spec.name, spec.amount, spec.days, f.plan.Id)
		sold, err := m503GrantTraffic(r, ctx, 2101, pkg.ID, product.Id, uint64(41+i))
		require.NoError(t, err)
		require.True(t, sold.PurchasedAt.Equal(start))
		require.True(t, sold.ExpiresAt.Equal(start.Add(time.Duration(spec.days)*24*time.Hour)))
		grants = append(grants, sold)
	}

	debit := PackageTrafficCharge{UserID: 2101, UserPackageID: pkg.ID, OccurredAt: start.Add(time.Minute),
		MonthlyQuota: 135, MonthlyUsed: 125, UsageBytes: 52}
	first := m503Charge(t, r, ctx, debit)
	require.Equal(t, biz.PackageTrafficAllocation{MonthlyBytes: 10,
		PackDebits: []biz.TrafficPackDebit{{PackID: grants[0].ID, Bytes: 40}, {PackID: grants[1].ID, Bytes: 2}}}, first)
	require.Zero(t, f.c.UserTrafficPack.GetX(ctx, grants[0].ID).RemainingBytes)
	require.EqualValues(t, 18, f.c.UserTrafficPack.GetX(ctx, grants[1].ID).RemainingBytes)
	require.EqualValues(t, 60, f.c.UserTrafficPack.GetX(ctx, grants[2].ID).RemainingBytes)

	debit.UserPackageID = sibling.ID
	debit.MonthlyUsed = 135
	debit.UsageBytes = 9
	require.Equal(t, biz.PackageTrafficAllocation{UncoveredBytes: 9, Exhausted: true}, m503Charge(t, r, ctx, debit))
	require.EqualValues(t, 18, f.c.UserTrafficPack.GetX(ctx, grants[1].ID).RemainingBytes)

	f.dns.now = time.Date(2026, time.November, 30, 16, 0, 0, 0, time.UTC)
	require.True(t, biz.PackageMonthStart(f.dns.now, f.repo.zone).Equal(f.dns.now))
	debit.UserPackageID = pkg.ID
	debit.OccurredAt = f.dns.now
	debit.MonthlyUsed = 0
	debit.UsageBytes = 5
	require.Equal(t, biz.PackageTrafficAllocation{MonthlyBytes: 5}, m503Charge(t, r, ctx, debit))
	require.Equal(t, wantQuota, m503Quota(t, r, ctx, 2101, pkg.ID))
	require.EqualValues(t, 18, f.c.UserTrafficPack.GetX(ctx, grants[1].ID).RemainingBytes)

	f.dns.now = pkg.ExpiresAt
	require.Zero(t, m503Quota(t, r, ctx, 2101, pkg.ID))
	debit.OccurredAt = f.dns.now
	err := r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, err := r.ConsumePackageTrafficTx(ctx, tx, debit)
		return err
	})
	require.True(t, pb.IsPackageEntitlementsErrorReasonNotApplicable(err), "%v", err)
	require.EqualValues(t, 18, f.c.UserTrafficPack.GetX(ctx, grants[1].ID).RemainingBytes)
	f.dns.now = f.dns.now.Add(time.Hour)
	renewed := f.renew(t, pkg.ID, 72*time.Hour)
	require.Equal(t, wantQuota, m503Quota(t, r, ctx, 2101, pkg.ID))
	list, err := r.ListSoldUpgradePacks(ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 3)
	for _, item := range list.Items {
		require.True(t, item.ExpiresAt.AsTime().Equal(renewed.ExpiresAt))
	}
	require.Zero(t, m503Quota(t, r, ctx, 2101, sibling.ID))

	// A plan replacement leaves entitlements attached to the same instance (R-PKG-19).
	alternate := m503AlternatePlan(t, f)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanID(alternate.Id).Exec(ctx))
	require.Equal(t, wantQuota, m503Quota(t, r, ctx, 2101, pkg.ID))
	debit.OccurredAt = grants[1].ExpiresAt
	debit.MonthlyUsed = 135
	debit.UsageBytes = 17
	last := m503Charge(t, r, ctx, debit)
	require.Equal(t, biz.PackageTrafficAllocation{PackDebits: []biz.TrafficPackDebit{{PackID: grants[2].ID, Bytes: 17}}}, last)
	expired := f.c.UserTrafficPack.GetX(ctx, grants[1].ID)
	require.EqualValues(t, 18, expired.RemainingBytes, "expired balance cannot be consumed")
	require.True(t, expired.ExpiresAt.Equal(start.Add(24*time.Hour)))
	require.EqualValues(t, 43, f.c.UserTrafficPack.GetX(ctx, grants[2].ID).RemainingBytes)
}

func TestM503PostgresRollbackAndConstraints(t *testing.T) {
	// R-PKG-09/14: rejected payment and metering transactions leave no partial writes.
	f := newM502(t)
	ctx := f.dns.ctx
	r := NewPackageEntitlementsRepo(f.dns.repo.Nodes)
	pkg := f.open(t, 2101, 72*time.Hour)
	product := m503Upgrade(t, r, ctx, pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, 4)
	fail := errors.New("fixture rollback after entitlement grant")
	err := r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		prepared, err := r.PrepareUpgradePackTx(ctx, tx, EntitlementPurchase{2101, pkg.ID, product.Id})
		if err != nil {
			return err
		}
		if _, err = r.GrantUpgradePackTx(ctx, tx, prepared, 61); err != nil {
			return err
		}
		return fail
	})
	require.ErrorIs(t, err, fail)
	require.Zero(t, f.c.UserUpgradePack.Query().CountX(ctx))
	require.JSONEq(t, `{}`, string(f.c.UserPackage.GetX(ctx, pkg.ID).ExtraQuotaJSON))

	soldUpgrade, err := m503GrantUpgrade(r, ctx, 2101, pkg.ID, product.Id, 61)
	require.NoError(t, err)
	_, err = m503GrantUpgrade(r, ctx, 2101, pkg.ID, product.Id, 61)
	requireM503PGCode(t, err, "23505")
	require.EqualValues(t, 4, m503Quota(t, r, ctx, 2101, pkg.ID).Domains)
	traffic := m503Traffic(t, r, ctx, "FAKE M503 rollback traffic", 70, 1)
	soldTraffic, err := m503GrantTraffic(r, ctx, 2101, pkg.ID, traffic.Id, 62)
	require.NoError(t, err)
	_, err = m503GrantTraffic(r, ctx, 2101, pkg.ID, traffic.Id, 62)
	requireM503PGCode(t, err, "23505")

	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, err := r.ConsumePackageTrafficTx(ctx, tx, PackageTrafficCharge{UserID: 2101, UserPackageID: pkg.ID,
			OccurredAt: f.dns.now, MonthlyQuota: 10, MonthlyUsed: 10, UsageBytes: 20})
		if err != nil {
			return err
		}
		return fail
	})
	require.ErrorIs(t, err, fail)
	require.EqualValues(t, 70, f.c.UserTrafficPack.GetX(ctx, soldTraffic.ID).RemainingBytes)

	for _, test := range []struct {
		sql, state string
		id         uint64
	}{
		{"UPDATE cdn_traffic_pack SET valid_days = 0 WHERE id=$1", "23514", traffic.Id},
		{"UPDATE cdn_traffic_pack SET price = 'NaN' WHERE id=$1", "23514", traffic.Id},
		{"UPDATE cdn_upgrade_pack SET type = 'UNSUPPORTED' WHERE id=$1", "23514", product.Id},
		{"UPDATE cdn_user_upgrade_pack SET quantity = -1 WHERE id=$1", "23514", soldUpgrade.ID},
		{"UPDATE cdn_user_upgrade_pack SET user_package_id = 9223372036854775807 WHERE id=$1", "23503", soldUpgrade.ID},
		{"DELETE FROM cdn_upgrade_pack WHERE id=$1", "23503", product.Id},
		{"DELETE FROM cdn_traffic_pack WHERE id=$1", "23503", traffic.Id},
		{"UPDATE cdn_user_traffic_pack SET remaining_bytes = -1 WHERE id=$1", "23514", soldTraffic.ID},
		{"UPDATE cdn_user_traffic_pack SET remaining_bytes = traffic_bytes + 1 WHERE id=$1", "23514", soldTraffic.ID},
		{"UPDATE cdn_user_traffic_pack SET expires_at = purchased_at WHERE id=$1", "23514", soldTraffic.ID},
		{"UPDATE cdn_user_traffic_pack SET traffic_pack_id = 9223372036854775807 WHERE id=$1", "23503", soldTraffic.ID},
	} {
		err := f.boundary.Exec(ctx, test.sql, []any{test.id}, nil)
		requireM503PGCode(t, err, test.state)
	}
	require.EqualValues(t, 70, f.c.UserTrafficPack.GetX(ctx, soldTraffic.ID).RemainingBytes)
}

func requireM503PGCode(t *testing.T, err error, state string) {
	t.Helper()
	var pg *pgconn.PgError
	require.ErrorAs(t, err, &pg)
	require.Equal(t, state, pg.Code)
}

func TestM503PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	priorFiles := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= "0025_" {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		priorFiles[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	hashes, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := hashes.MarshalText()
	require.NoError(t, err)
	priorFiles["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(priorFiles, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	f := newM403(t, c, "postgres")
	group := c.PackageGroup.Create().SetName("FAKE M503 prior group").SaveX(f.dns.ctx)
	plan := c.PackagePlan.Create().SetName("FAKE M503 prior plan").SetGroupID(group.ID).SetAreaID(f.nodes[0].AreaID).
		SetSaleScope("PUBLIC").SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SaveX(f.dns.ctx)
	now := f.dns.now.Truncate(time.Microsecond)
	packageRow := c.UserPackage.Create().SetUserID(2101).SetPlanID(plan.ID).SetName("FAKE M503 prior sale").
		SetPlanSnapshotJSON(json.RawMessage(`{"trafficQuotaBytes":"100"}`)).
		SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SetRootDomain(f.dns.root.GetDomain()).
		SetDNSAccountID(f.dns.root.GetDnsAccountId()).SetCnameLabel("abcdef123456").
		SetCnameFqdn("abcdef123456." + f.dns.root.GetDomain()).SetLineFqdn(f.group.GetResolveLabel() + "." + f.dns.root.GetDomain()).
		SetStartedAt(now).SetExpiresAt(now.Add(time.Hour)).SetCnameDeleteAfter(now.Add(25 * time.Hour)).
		SetCurrentMonthStart(biz.PackageMonthStart(now, time.UTC)).SetUsedBytes(22).SaveX(f.dns.ctx)

	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	// An obstruction at the last sold table rolls back the whole 0025 DDL.
	_, err = db.ExecContext(ctx, "CREATE TABLE cdn_user_upgrade_pack (probe bigint)")
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), "0025_package_entitlements.sql")
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var partial bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_upgrade_pack') IS NOT NULL OR to_regclass('cdn_traffic_pack') IS NOT NULL OR to_regclass('cdn_user_traffic_pack') IS NOT NULL").Scan(&partial))
	require.False(t, partial)
	_, err = db.ExecContext(ctx, "DROP TABLE cdn_user_upgrade_pack")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	after := c.UserPackage.GetX(f.dns.ctx, packageRow.ID)
	require.Equal(t, packageRow.CnameFqdn, after.CnameFqdn)
	require.EqualValues(t, 22, after.UsedBytes)
	require.JSONEq(t, string(packageRow.PlanSnapshotJSON), string(after.PlanSnapshotJSON))
	require.Zero(t, c.UserTrafficPack.Query().CountX(f.dns.ctx))
	require.Zero(t, c.UserUpgradePack.Query().CountX(f.dns.ctx))
}

func TestM503PostgresConcurrentDebit(t *testing.T) {
	// R-PKG-09: the package row lock serializes pack debits without the global inventory lock.
	f := newM502(t)
	ctx := f.dns.ctx
	r := NewPackageEntitlementsRepo(f.dns.repo.Nodes)
	pkg := f.open(t, 2101, 72*time.Hour)
	product := m503Traffic(t, r, ctx, "FAKE M503 concurrent", 60, 1)
	sold, err := m503GrantTraffic(r, ctx, 2101, pkg.ID, product.Id, 71)
	require.NoError(t, err)
	// Use plain PostgreSQL transactions here. The DNS fixture's commit hook
	// tracks call order for single-threaded tests.
	db := f.boundary.Driver.(*entsql.Driver).DB()
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	input := PackageTrafficCharge{UserID: 2101, UserPackageID: pkg.ID, OccurredAt: f.dns.now,
		MonthlyQuota: 10, MonthlyUsed: 10, UsageBytes: 40}

	type outcome struct {
		result biz.PackageTrafficAllocation
		err    error
	}
	start := make(chan struct{})
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			<-start
			tx, err := client.Tx(ctx)
			if err != nil {
				results <- outcome{err: err}
				return
			}
			result, err := r.ConsumePackageTrafficTx(ctx, tx, input)
			if err != nil {
				results <- outcome{err: errors.Join(err, tx.Rollback())}
				return
			}
			results <- outcome{result: result, err: tx.Commit()}
		}()
	}
	close(start)
	var debited, uncovered int64
	for range 2 {
		got := <-results
		require.NoError(t, got.err)
		require.Len(t, got.result.PackDebits, 1)
		require.Equal(t, sold.ID, got.result.PackDebits[0].PackID)
		debited += got.result.PackDebits[0].Bytes
		uncovered += got.result.UncoveredBytes
	}
	require.EqualValues(t, 60, debited)
	require.EqualValues(t, 20, uncovered)
	require.Zero(t, f.c.UserTrafficPack.GetX(ctx, sold.ID).RemainingBytes)
}
