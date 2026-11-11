//go:build integration

package data

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/couponusage"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"cdn-go/pkg/money"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func m504Fixture(t *testing.T) (*m502Fixture, *MarketingRepo) {
	t.Helper()
	f := newM502(t)
	f.dns.now = time.Date(2026, time.November, 11, 9, 0, 0, 0, time.UTC)
	return f, NewMarketingRepo(f.dns.repo.Nodes)
}

func m504RuleInput(name, percent string, at time.Time) *pb.MarketingRule {
	return &pb.MarketingRule{
		Name: name, Category: pb.MarketingCategory_MARKETING_CATEGORY_NEW,
		DiscountType: pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT, DiscountValue: percent,
		StartsAt: timestamppb.New(at), EndsAt: timestamppb.New(at.Add(time.Hour)),
	}
}

func m504CouponInput(code string, at time.Time) *pb.Coupon {
	return &pb.Coupon{
		Code: code, DiscountType: pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT,
		DiscountValue: "50", MinAmount: "0", StartsAt: timestamppb.New(at), EndsAt: timestamppb.New(at.Add(time.Hour)),
	}
}

func m504Input(t *testing.T, owner uint32, planID uint64, value string, code *string) PackagePriceInput {
	t.Helper()
	original, err := money.Parse(value)
	require.NoError(t, err)
	return PackagePriceInput{UserID: owner, PlanID: planID, OriginalAmount: original,
		Category: pb.MarketingCategory_MARKETING_CATEGORY_NEW, Duration: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		CouponCode: code}
}

func m504InTx(ctx context.Context, c *ent.Client, run func(*ent.Tx) error) (err error) {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err = run(tx); err != nil {
		return err
	}
	err = tx.Commit()
	committed = err == nil
	return err
}

func m504Checkout(ctx context.Context, r *MarketingRepo, input PackagePriceInput, orderID uint64) (quote biz.PackagePriceQuote, err error) {
	err = m504InTx(ctx, r.nodes.client, func(tx *ent.Tx) error {
		prepared, err := r.PreparePackagePriceTx(ctx, tx, input)
		if err != nil {
			return err
		}
		quote = prepared.Quote()
		return r.RecordCouponUsageTx(ctx, tx, prepared, orderID)
	})
	return quote, err
}

func TestM504PostgresCatalogAndQuote(t *testing.T) {
	// R-PKG-15/U-071/U-072: real group eligibility, two exact discount stages, and revision checks.
	f, r := m504Fixture(t)
	ctx := f.dns.ctx
	first := f.c.CustomerProfile.Query().Where(customerprofile.UserIDEQ(2101)).OnlyX(ctx)
	second := f.c.CustomerProfile.Query().Where(customerprofile.UserIDEQ(2102)).OnlyX(ctx)
	otherGroup := f.c.UserGroup.Create().SetName("FAKE M504 alternate customers").SaveX(ctx)
	require.NoError(t, f.c.CustomerProfile.UpdateOne(second).SetUserGroupID(otherGroup.ID).Exec(ctx))

	globalInput := m504RuleInput("FAKE global offer", "90", f.dns.now)
	globalInput.Priority = -1
	global, err := r.CreateMarketingRule(ctx, &pb.CreateMarketingRuleRequest{Data: globalInput})
	require.NoError(t, err)
	require.True(t, global.GetEnabled())

	rule := m504RuleInput("FAKE grouped offer", "80", f.dns.now)
	rule.Duration = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH
	rule.UserGroupIds = []uint64{first.UserGroupID}
	rule.Priority = 11
	earlier, err := r.CreateMarketingRule(ctx, &pb.CreateMarketingRuleRequest{Data: rule})
	require.NoError(t, err)
	rule.Name = "FAKE newest grouped offer"
	rule.DiscountValue = "50"
	newest, err := r.CreateMarketingRule(ctx, &pb.CreateMarketingRuleRequest{Data: rule})
	require.NoError(t, err)
	require.Greater(t, newest.Id, earlier.Id)

	rule.Name = "FAKE disabled high priority"
	rule.Priority = 99
	rule.Enabled = trans.Ptr(false)
	disabled, err := r.CreateMarketingRule(ctx, &pb.CreateMarketingRuleRequest{Data: rule})
	require.NoError(t, err)
	require.False(t, disabled.GetEnabled())

	couponInput := m504CouponInput("  fake-test-50  ", f.dns.now)
	couponInput.MinAmount = "0.500003"
	couponInput.Categories = []pb.MarketingCategory{pb.MarketingCategory_MARKETING_CATEGORY_NEW}
	couponInput.PlanIds = []uint64{f.plan.Id}
	coupon, err := r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: couponInput})
	require.NoError(t, err)
	require.True(t, coupon.GetEnabled())
	require.Equal(t, "FAKE-TEST-50", coupon.Code)
	_, err = r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: couponInput})
	require.True(t, pb.IsPackageMarketingErrorReasonCouponCodeConflict(err), "%v", err)

	input := m504Input(t, 2101, f.plan.Id, "1.000005", trans.Ptr("\tFake-test-50\n"))
	price, err := r.QuotePackagePrice(ctx, input)
	require.NoError(t, err)
	require.Equal(t, newest.Id, price.Marketing.ID)
	require.Equal(t, coupon.Id, price.Coupon.ID)
	require.Equal(t, "0.250002", price.PayableAmount.String())
	require.Zero(t, f.c.CouponUsage.Query().CountX(ctx), "preview leaves no usage")

	wrongPlan := input
	wrongPlan.PlanID = m503AlternatePlan(t, f).Id
	_, err = r.QuotePackagePrice(ctx, wrongPlan)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	wrongCategory := input
	wrongCategory.Category = pb.MarketingCategory_MARKETING_CATEGORY_RENEW
	_, err = r.QuotePackagePrice(ctx, wrongCategory)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	for _, invalid := range []string{" FAKE-NOT-FOUND ", "   "} {
		bad := input
		bad.CouponCode = &invalid
		_, err = r.QuotePackagePrice(ctx, bad)
		require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	}

	other := m504Input(t, 2102, f.plan.Id, "1", nil)
	unrestricted, err := r.QuotePackagePrice(ctx, other)
	require.NoError(t, err)
	require.Equal(t, global.Id, unrestricted.Marketing.ID)
	updated, err := r.UpdateMarketingRule(ctx, &pb.UpdateMarketingRuleRequest{
		Id: newest.Id, Revision: newest.Revision, Data: &pb.MarketingRule{Name: "FAKE unrestricted high priority"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "user_group_ids", "duration"}},
	})
	require.NoError(t, err)
	require.Empty(t, updated.UserGroupIds)
	require.Equal(t, pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED, updated.Duration)
	require.Equal(t, newest.DiscountValue, updated.DiscountValue)
	_, err = r.SetMarketingRuleEnabled(ctx, &pb.ChangeMarketingRuleStatusRequest{Id: newest.Id, Revision: newest.Revision}, false)
	require.True(t, pb.IsPackageMarketingErrorReasonConflictRevision(err), "%v", err)
	unrestricted, err = r.QuotePackagePrice(ctx, other)
	require.NoError(t, err)
	require.Equal(t, updated.Id, unrestricted.Marketing.ID)
	require.Equal(t, updated.Revision, unrestricted.Marketing.Revision)

	list, err := r.ListMarketingRules(ctx, &paging.PagingRequest{
		FilteringType: &paging.PagingRequest_Query{Query: `{"name__contains":"unrestricted"}`},
		FieldMask:     &fieldmaskpb.FieldMask{Paths: []string{"id", "name"}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, list.Total)
	require.Len(t, list.Items, 1)
	require.Equal(t, updated.Id, list.Items[0].Id)
	require.Empty(t, list.Items[0].DiscountValue)
	_, err = r.ListCoupons(ctx, &paging.PagingRequest{OrderBy: trans.Ptr("plan_ids")})
	require.EqualValues(t, 400, kerrors.Code(err))

	for _, bad := range []*pb.MarketingRule{
		{Name: "FAKE missing window", Category: rule.Category, DiscountType: rule.DiscountType, DiscountValue: "50"},
		{Name: "FAKE add-on with period", Category: pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK,
			Duration: rule.Duration, DiscountType: rule.DiscountType, DiscountValue: "50", StartsAt: rule.StartsAt, EndsAt: rule.EndsAt},
		{Name: "FAKE invalid group", Category: rule.Category, DiscountType: rule.DiscountType, DiscountValue: "50",
			UserGroupIds: []uint64{otherGroup.ID + 1000}, StartsAt: rule.StartsAt, EndsAt: rule.EndsAt},
	} {
		_, err = r.CreateMarketingRule(ctx, &pb.CreateMarketingRuleRequest{Data: bad})
		require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(err), "%v", err)
	}
	f.dns.now = coupon.EndsAt.AsTime()
	_, err = r.QuotePackagePrice(ctx, input)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
}

func TestM504PostgresCouponHistory(t *testing.T) {
	// U-071: an unused coupon may be renamed. Committed uses pin its code and preserve history.
	f, r := m504Fixture(t)
	ctx := f.dns.ctx
	coupon, err := r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: m504CouponInput("FAKE-BEFORE", f.dns.now)})
	require.NoError(t, err)
	renamed, err := r.UpdateCoupon(ctx, &pb.UpdateCouponRequest{
		Id: coupon.Id, Revision: coupon.Revision, Data: &pb.Coupon{Code: "  fake-after  "},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"code"}},
	})
	require.NoError(t, err)
	require.Equal(t, "FAKE-AFTER", renamed.Code)

	input := m504Input(t, 2101, f.plan.Id, "25", trans.Ptr("fake-after"))
	_, err = r.QuotePackagePrice(ctx, m504Input(t, 2101, f.plan.Id, "25", trans.Ptr("fake-before")))
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	rollback := errors.New("FAKE checkout payment failure")
	err = m504InTx(ctx, f.c, func(tx *ent.Tx) error {
		prepared, err := r.PreparePackagePriceTx(ctx, tx, input)
		if err != nil {
			return err
		}
		if err = r.RecordCouponUsageTx(ctx, tx, prepared, 501); err != nil {
			return err
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	require.Zero(t, f.c.CouponUsage.Query().CountX(ctx))
	price, err := m504Checkout(ctx, r, input, 501)
	require.NoError(t, err)
	require.Equal(t, "12.5", price.PayableAmount.String())
	require.Equal(t, renamed.Revision, price.Coupon.Revision)

	_, err = r.UpdateCoupon(ctx, &pb.UpdateCouponRequest{
		Id: coupon.Id, Revision: renamed.Revision, Data: &pb.Coupon{Code: "FAKE-AFTER-USE"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"code"}},
	})
	require.True(t, pb.IsPackageMarketingErrorReasonCouponCodeLocked(err), "%v", err)
	revised, err := r.UpdateCoupon(ctx, &pb.UpdateCouponRequest{
		Id: coupon.Id, Revision: renamed.Revision, Data: &pb.Coupon{Code: " fake-after ", DiscountValue: "75"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"code", "discount_value"}},
	})
	require.NoError(t, err)
	require.Equal(t, "FAKE-AFTER", revised.Code)
	current, err := r.QuotePackagePrice(ctx, input)
	require.NoError(t, err)
	require.Equal(t, "18.75", current.PayableAmount.String())
	require.Equal(t, "12.5", price.PayableAmount.String(), "historical quote is a value snapshot")

	disabled, err := r.SetCouponEnabled(ctx, &pb.ChangeCouponStatusRequest{Id: coupon.Id, Revision: revised.Revision}, false)
	require.NoError(t, err)
	require.False(t, disabled.GetEnabled())
	_, err = r.QuotePackagePrice(ctx, input)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	readBack, err := r.GetCoupon(ctx, coupon.Id)
	require.NoError(t, err)
	require.Equal(t, disabled.Revision, readBack.Revision)

	usage, err := r.ListCouponUsages(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{
		Query: fmt.Sprintf(`{"couponId":"%d","userId":"2101","orderId":"501"}`, coupon.Id),
	}})
	require.NoError(t, err)
	require.EqualValues(t, 1, usage.Total)
	require.Len(t, usage.Items, 1)
	require.Equal(t, "FAKE-AFTER", usage.Items[0].Code)
	require.EqualValues(t, 501, usage.Items[0].OrderId)
	require.True(t, usage.Items[0].CreatedAt.AsTime().Equal(f.dns.now))

	// An order may carry only one coupon, and an audited coupon has a protected parent.
	other, err := r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: m504CouponInput("FAKE-DIFFERENT", f.dns.now)})
	require.NoError(t, err)
	_, err = m504Checkout(ctx, r, m504Input(t, 2101, f.plan.Id, "25", &other.Code), 501)
	requireM503PGCode(t, err, "23505")
	require.Equal(t, 1, f.c.CouponUsage.Query().CountX(ctx))
	err = f.boundary.Exec(ctx, "DELETE FROM cdn_coupon WHERE id = $1", []any{coupon.Id}, nil)
	requireM503PGCode(t, err, "23503")
}

func TestM504PostgresCouponTransactionBinding(t *testing.T) {
	// U-071: prepared checkouts are bound to the transaction that holds the coupon row.
	f, r := m504Fixture(t)
	ctx := f.dns.ctx
	d := m504CouponInput("FAKE-TX-BOUND", f.dns.now)
	d.TotalLimit = 1
	coupon, err := r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: d})
	require.NoError(t, err)
	input := m504Input(t, 2101, f.plan.Id, "25", &coupon.Code)
	require.NoError(t, m504InTx(ctx, f.c, func(tx *ent.Tx) error {
		first, err := r.PreparePackagePriceTx(ctx, tx, input)
		if err != nil {
			return err
		}
		second, err := r.PreparePackagePriceTx(ctx, tx, input)
		if err != nil {
			return err
		}
		err = m504InTx(ctx, f.c, func(other *ent.Tx) error {
			return r.RecordCouponUsageTx(ctx, other, first, 511)
		})
		require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(err), "%v", err)

		if err = r.RecordCouponUsageTx(ctx, tx, first, 512); err != nil {
			return err
		}
		err = r.RecordCouponUsageTx(ctx, tx, first, 513)
		require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(err), "%v", err)
		err = r.RecordCouponUsageTx(ctx, tx, second, 514)
		require.True(t, pb.IsPackageMarketingErrorReasonCouponLimitReached(err), "%v", err)
		return nil
	}))
	record := f.c.CouponUsage.Query().Where(couponusage.CouponIDEQ(coupon.Id)).OnlyX(ctx)
	require.EqualValues(t, 512, record.OrderID)
	_, err = r.QuotePackagePrice(ctx, input)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponLimitReached(err), "%v", err)
}

func TestM504PostgresConcurrentCouponLimits(t *testing.T) {
	// U-071: independent READ COMMITTED transactions must not both spend the final use.
	f, r := m504Fixture(t)
	ctx := f.dns.ctx
	for _, tc := range []struct {
		name           string
		first, second  uint32
		total, perUser uint64
	}{
		{"total", 2101, 2102, 1, 0},
		{"per-user", 2101, 2101, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := m504CouponInput("FAKE-LIMIT-"+tc.name, f.dns.now)
			d.TotalLimit, d.PerUserLimit = tc.total, tc.perUser
			coupon, err := r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: d})
			require.NoError(t, err)
			start := make(chan struct{})
			results := make(chan error, 2)
			for i, user := range []uint32{tc.first, tc.second} {
				input := m504Input(t, user, f.plan.Id, "25", &coupon.Code)
				go func() {
					<-start
					_, err := m504Checkout(ctx, r, input, coupon.Id*10+uint64(i))
					results <- err
				}()
			}
			close(start)
			var successes, exhausted int
			for range 2 {
				err := <-results
				if err == nil {
					successes++
				} else {
					require.True(t, pb.IsPackageMarketingErrorReasonCouponLimitReached(err), "%v", err)
					exhausted++
				}
			}
			require.Equal(t, 1, successes)
			require.Equal(t, 1, exhausted)
			require.Equal(t, 1, f.c.CouponUsage.Query().Where(couponusage.CouponIDEQ(coupon.Id)).CountX(ctx))
		})
	}
}

func TestM504PostgresCouponLocksAgainstAdminEdits(t *testing.T) {
	// U-071: a checkout fences code edits until its usage is committed or rolled back.
	f, r := m504Fixture(t)
	ctx := f.dns.ctx
	coupon, err := r.CreateCoupon(ctx, &pb.CreateCouponRequest{Data: m504CouponInput("FAKE-LOCKED-TX", f.dns.now)})
	require.NoError(t, err)
	input := m504Input(t, 2101, f.plan.Id, "25", &coupon.Code)
	require.NoError(t, m504InTx(ctx, f.c, func(tx *ent.Tx) error {
		prepared, err := r.PreparePackagePriceTx(ctx, tx, input)
		if err != nil {
			return err
		}
		err = m504InTx(ctx, f.c, func(other *ent.Tx) error {
			if _, err := other.Client().ExecContext(ctx, "SET LOCAL lock_timeout = '150ms'"); err != nil {
				return err
			}
			return other.Coupon.UpdateOneID(coupon.Id).SetCode("FAKE-RENAME").Exec(ctx)
		})
		requireM503PGCode(t, err, "55P03")
		return r.RecordCouponUsageTx(ctx, tx, prepared, 521)
	}))
}

func TestM504PostgresMigrationAndConstraints(t *testing.T) {
	// §8.5/U-071: validate the actual 0026 migration over a populated 0025 database.
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	source := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= "0026_" {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	hashes, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := hashes.MarshalText()
	require.NoError(t, err)
	source["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(source, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))

	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	f := newM403(t, c, "postgres")
	r := NewMarketingRepo(f.dns.repo.Nodes)
	traffic := m503Traffic(t, NewPackageEntitlementsRepo(f.dns.repo.Nodes), f.dns.ctx, "FAKE M504 prior traffic", 39, 2)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE TABLE cdn_coupon_usage (probe bigint)")
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), "0026_package_marketing.sql")
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var partial bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_coupon') IS NOT NULL OR to_regclass('cdn_marketing_rule') IS NOT NULL").Scan(&partial))
	require.False(t, partial)
	_, err = db.ExecContext(ctx, "DROP TABLE cdn_coupon_usage")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	require.Equal(t, traffic.Name, c.TrafficPack.GetX(f.dns.ctx, traffic.Id).Name)

	coupon, err := r.CreateCoupon(f.dns.ctx, &pb.CreateCouponRequest{Data: m504CouponInput("FAKE-CONSTRAINT", f.dns.now)})
	require.NoError(t, err)
	rule, err := r.CreateMarketingRule(f.dns.ctx, &pb.CreateMarketingRuleRequest{Data: m504RuleInput("FAKE rule constraint", "50", f.dns.now)})
	require.NoError(t, err)
	for _, invalid := range []struct {
		query string
		id    uint64
	}{
		{"UPDATE cdn_coupon SET discount_value = 100.000001 WHERE id = $1", coupon.Id},
		{"UPDATE cdn_coupon SET discount_value = 'NaN' WHERE id = $1", coupon.Id},
		{"UPDATE cdn_coupon SET min_amount = -1 WHERE id = $1", coupon.Id},
		{"UPDATE cdn_coupon SET total_limit = -1 WHERE id = $1", coupon.Id},
		{"UPDATE cdn_coupon SET code = '   ' WHERE id = $1", coupon.Id},
		{"UPDATE cdn_coupon SET ends_at = starts_at WHERE id = $1", coupon.Id},
		{"UPDATE cdn_marketing_rule SET revision = 0 WHERE id = $1", rule.Id},
		{"UPDATE cdn_marketing_rule SET category = 'TRAFFIC_PACK', duration = 'MONTH' WHERE id = $1", rule.Id},
		{"UPDATE cdn_marketing_rule SET discount_value = 0 WHERE id = $1", rule.Id},
	} {
		_, err := db.ExecContext(ctx, invalid.query, invalid.id)
		requireM503PGCode(t, err, "23514")
	}
	require.Zero(t, c.CouponUsage.Query().CountX(f.dns.ctx))
}
