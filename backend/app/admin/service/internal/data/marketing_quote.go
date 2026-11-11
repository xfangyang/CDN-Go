package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/coupon"
	"cdn-go/app/admin/service/internal/data/ent/couponusage"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/marketingrule"
	"cdn-go/pkg/money"
)

// PackagePriceInput uses the plan and price already resolved on the server.
// A nil CouponCode omits the coupon. A supplied blank or invalid code is an error.
type PackagePriceInput struct {
	UserID         uint32
	PlanID         uint64
	Category       pb.MarketingCategory
	Duration       pb.PackageBillingPeriod
	OriginalAmount money.Amount
	CouponCode     *string
}

type PreparedPackagePrice struct {
	tx       *ent.Tx
	userID   uint32
	coupon   *ent.Coupon
	at       time.Time
	quote    biz.PackagePriceQuote
	recorded bool
}

func (p *PreparedPackagePrice) Quote() biz.PackagePriceQuote { return p.quote }

// QuotePackagePrice reads current marketing settings without reserving a coupon.
func (r *MarketingRepo) QuotePackagePrice(ctx context.Context, input PackagePriceInput) (biz.PackagePriceQuote, error) {
	prepared, err := r.readPackagePrice(ctx, r.nodes.client, input, false)
	if err != nil {
		return biz.PackagePriceQuote{}, err
	}
	return prepared.quote, nil
}

// PreparePackagePriceTx prices checkout inside the caller's PostgreSQL READ
// COMMITTED transaction. The coupon row lock covers usage counts and admin edits
// until commit. M5-06 records the order, debit and coupon use in this transaction.
func (r *MarketingRepo) PreparePackagePriceTx(ctx context.Context, tx *ent.Tx, input PackagePriceInput) (*PreparedPackagePrice, error) {
	if tx == nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("下单报价需要账务事务")
	}
	prepared, err := r.readPackagePrice(ctx, tx.Client(), input, true)
	if err != nil {
		return nil, err
	}
	prepared.tx = tx
	return prepared, nil
}

func (r *MarketingRepo) readPackagePrice(ctx context.Context, c *ent.Client, input PackagePriceInput, checkout bool) (*PreparedPackagePrice, error) {
	if input.UserID == 0 {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("客户报价身份无效")
	}
	profile, err := c.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(input.UserID))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("客户报价身份无效")
	}
	if err != nil {
		return nil, err
	}

	couponRow, err := r.findPackageCoupon(ctx, c, input.CouponCode, checkout)
	if err != nil {
		return nil, err
	}
	// A transaction waiting for a coupon can resume on the other side of its window.
	scope := biz.PackagePriceContext{UserGroupID: profile.UserGroupID, PlanID: input.PlanID,
		Category: input.Category, Duration: input.Duration, At: r.nodes.Now().UTC().Truncate(time.Microsecond)}
	if err := biz.ValidatePackagePriceContext(scope); err != nil {
		return nil, err
	}
	rules, err := matchingPackageMarketingRules(ctx, c, scope)
	if err != nil {
		return nil, err
	}
	var requestedCoupon *biz.PackageCoupon
	if couponRow != nil {
		loaded, err := couponWithUsage(ctx, c, couponRow, input.UserID)
		if err != nil {
			return nil, err
		}
		requestedCoupon = &loaded
	}
	result, err := biz.CalculatePackagePrice(scope, input.OriginalAmount, rules, requestedCoupon)
	if err != nil {
		return nil, err
	}
	return &PreparedPackagePrice{userID: input.UserID, at: scope.At, coupon: couponRow, quote: result}, nil
}

func matchingPackageMarketingRules(ctx context.Context, c *ent.Client, scope biz.PackagePriceContext) ([]biz.PackageMarketingRule, error) {
	query := c.MarketingRule.Query().Where(
		marketingrule.CategoryEQ(marketingrule.Category(marketingCategoryCode(scope.Category))),
		marketingrule.EnabledEQ(true), marketingrule.StartsAtLTE(scope.At), marketingrule.EndsAtGT(scope.At))
	if scope.Duration == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED {
		query.Where(marketingrule.DurationIsNil())
	} else {
		query.Where(marketingrule.Or(marketingrule.DurationIsNil(),
			marketingrule.DurationEQ(marketingrule.Duration(marketingPeriodCode(scope.Duration)))))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	rules := make([]biz.PackageMarketingRule, 0, len(rows))
	for _, row := range rows {
		rules = append(rules, biz.PackageMarketingRule{
			ID: row.ID, Revision: row.Revision, Name: row.Name, UserGroupIDs: row.UserGroupIds,
			Category: marketingCategoryFromCode(string(row.Category)), Duration: marketingRulePeriod(row),
			DiscountType: marketingDiscountFromCode(string(row.DiscountType)), Value: row.DiscountValue,
			StartsAt: row.StartsAt, EndsAt: row.EndsAt, Priority: row.Priority, Enabled: row.Enabled,
		})
	}
	return rules, nil
}

func (r *MarketingRepo) findPackageCoupon(ctx context.Context, c *ent.Client, raw *string, checkout bool) (*ent.Coupon, error) {
	if raw == nil {
		return nil, nil
	}
	code, err := biz.NormalizeCouponCode(*raw)
	if err != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonCouponUnavailable("优惠码无效或不适用于本次购买").WithCause(err)
	}
	query := c.Coupon.Query().Where(coupon.CodeEQ(code))
	if checkout && r.nodes.driver == "postgres" {
		query.ForUpdate()
	}
	row, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, pb.ErrorPackageMarketingErrorReasonCouponUnavailable("优惠码无效或不适用于本次购买")
	}
	return row, err
}

func couponWithUsage(ctx context.Context, c *ent.Client, row *ent.Coupon, owner uint32) (biz.PackageCoupon, error) {
	result := biz.PackageCoupon{
		ID: row.ID, Revision: row.Revision, Code: row.Code, Categories: couponCategories(row), PlanIDs: row.PlanIds,
		DiscountType: marketingDiscountFromCode(string(row.DiscountType)), Value: row.DiscountValue, MinAmount: row.MinAmount,
		TotalLimit: row.TotalLimit, PerUserLimit: row.PerUserLimit, StartsAt: row.StartsAt, EndsAt: row.EndsAt, Enabled: row.Enabled,
	}
	query := c.CouponUsage.Query().Where(couponusage.CouponIDEQ(row.ID))
	if row.TotalLimit != 0 {
		total, err := query.Clone().Count(ctx)
		if err != nil {
			return biz.PackageCoupon{}, err
		}
		result.UsedTotal = uint64(total)
	}
	if row.PerUserLimit != 0 {
		total, err := query.Where(couponusage.UserIDEQ(uint64(owner))).Count(ctx)
		if err != nil {
			return biz.PackageCoupon{}, err
		}
		result.UsedByUser = uint64(total)
	}
	return result, nil
}

// RecordCouponUsageTx records at most one use for the prepared checkout. A quote
// without a coupon succeeds without a ledger row. The caller must roll back the
// order, balance and usage together on any error.
func (r *MarketingRepo) RecordCouponUsageTx(ctx context.Context, tx *ent.Tx, prepared *PreparedPackagePrice, orderID uint64) error {
	if tx == nil || prepared == nil || prepared.tx != tx || prepared.recorded || !biz.ValidNodeID(orderID) {
		return pb.ErrorPackageMarketingErrorReasonInvalidRequest("用券事务或订单无效")
	}
	if prepared.coupon != nil {
		// Recount to include an earlier use written in this same transaction.
		current, err := couponWithUsage(ctx, tx.Client(), prepared.coupon, prepared.userID)
		if err != nil {
			return err
		}
		if err := current.CheckCapacity(); err != nil {
			return err
		}
		if err := tx.CouponUsage.Create().SetCouponID(current.ID).SetUserID(uint64(prepared.userID)).
			SetOrderID(orderID).SetCreatedAt(prepared.at).SetUpdatedAt(prepared.at).Exec(ctx); err != nil {
			return err
		}
	}
	prepared.recorded = true
	return nil
}
