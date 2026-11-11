package biz

import (
	"encoding/json"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	"github.com/stretchr/testify/require"
)

func m504Amount(t *testing.T, value string) money.Amount {
	t.Helper()
	amount, err := money.Parse(value)
	require.NoError(t, err)
	return amount
}

func m504PriceContext() PackagePriceContext {
	return PackagePriceContext{UserGroupID: 8, PlanID: 13, Category: pb.MarketingCategory_MARKETING_CATEGORY_NEW,
		Duration: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		At:       time.Date(2026, time.November, 11, 9, 0, 0, 0, time.UTC)}
}

func m504PriceRule(t *testing.T, at time.Time, price string) PackageMarketingRule {
	t.Helper()
	return PackageMarketingRule{ID: 7, Revision: 2, Name: "FAKE marketing fixture", Category: pb.MarketingCategory_MARKETING_CATEGORY_NEW,
		DiscountType: pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT, Value: m504Amount(t, price),
		StartsAt: at, EndsAt: at.Add(time.Hour), Enabled: true}
}

func m504PriceCoupon(t *testing.T, at time.Time, price string) PackageCoupon {
	t.Helper()
	return PackageCoupon{ID: 11, Revision: 5, Code: "FAKE-COUPON",
		DiscountType: pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT, Value: m504Amount(t, price),
		StartsAt: at, EndsAt: at.Add(time.Hour), Enabled: true}
}

func TestM504PriceRoundsEachStage(t *testing.T) {
	// R-PKG-15/U-071: rounding only once would produce 0.250001.
	scope := m504PriceContext()
	rule := m504PriceRule(t, scope.At, "50")
	coupon := m504PriceCoupon(t, scope.At, "50")
	coupon.MinAmount = m504Amount(t, "0.500003")
	quote, err := CalculatePackagePrice(scope, m504Amount(t, "1.000005"), []PackageMarketingRule{rule}, &coupon)
	require.NoError(t, err)
	require.Equal(t, "0.500003", quote.AfterMarketingAmount.String())
	require.Equal(t, "0.500002", quote.Marketing.Amount.String())
	require.Equal(t, "0.250001", quote.Coupon.Amount.String())
	require.Equal(t, "0.250002", quote.PayableAmount.String())
	require.Equal(t, "0.750003", quote.DiscountAmount.String())

	snapshot, err := json.Marshal(quote)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"original_amount":"1.000005","after_marketing_amount":"0.500003","payable_amount":"0.250002","discount_amount":"0.750003",
		"marketing":{"id":"7","revision":"2","name":"FAKE marketing fixture","discount_type":"MARKETING_DISCOUNT_TYPE_PERCENT","value":"50","amount":"0.500002"},
		"coupon":{"id":"11","revision":"5","code":"FAKE-COUPON","discount_type":"MARKETING_DISCOUNT_TYPE_PERCENT","value":"50","amount":"0.250001"}
	}`, string(snapshot))

	coupon.MinAmount = m504Amount(t, "0.500004")
	_, err = CalculatePackagePrice(scope, quote.OriginalAmount, []PackageMarketingRule{rule}, &coupon)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponMinAmount(err), "%v", err)
}

func TestM504PriceMarketingScopeAndPriority(t *testing.T) {
	// U-071/U-072: eligibility precedes selection by descending priority and ID.
	scope := m504PriceContext()
	global := m504PriceRule(t, scope.At, "40")
	global.ID, global.Priority = 1, -3
	base := m504PriceRule(t, scope.At, "80")
	base.UserGroupIDs = []uint64{8, 9}
	base.Duration = scope.Duration
	base.Priority = 5
	winner := base
	winner.ID = 8
	winner.Value = m504Amount(t, "85")

	disabled := winner
	disabled.ID, disabled.Priority, disabled.Enabled = 100, 500, false
	expired := winner
	expired.ID, expired.Priority = 101, 500
	expired.StartsAt, expired.EndsAt = scope.At.Add(-time.Hour), scope.At
	future := winner
	future.ID, future.Priority, future.StartsAt = 102, 500, scope.At.Add(time.Second)
	wrongGroup := winner
	wrongGroup.ID, wrongGroup.Priority, wrongGroup.UserGroupIDs = 103, 500, []uint64{18}
	wrongPeriod := winner
	wrongPeriod.ID, wrongPeriod.Priority, wrongPeriod.Duration = 104, 500, pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR
	wrongAction := winner
	wrongAction.ID, wrongAction.Priority, wrongAction.Category = 105, 500, pb.MarketingCategory_MARKETING_CATEGORY_RENEW

	rules := []PackageMarketingRule{wrongGroup, winner, expired, base, disabled, wrongPeriod, wrongAction, future, global}
	quote, err := CalculatePackagePrice(scope, m504Amount(t, "100"), rules, nil)
	require.NoError(t, err)
	require.Equal(t, winner.ID, quote.Marketing.ID)
	require.Equal(t, "85", quote.PayableAmount.String())

	scope.UserGroupID = 19
	quote, err = CalculatePackagePrice(scope, m504Amount(t, "100"), rules, nil)
	require.NoError(t, err)
	require.Equal(t, global.ID, quote.Marketing.ID)
	require.Equal(t, "40", quote.PayableAmount.String())
}

func TestM504CouponApplicabilityAndCapacity(t *testing.T) {
	// U-071/U-072: zero limits are unlimited. Empty scopes allow all four purchase actions.
	scope := m504PriceContext()
	coupon := m504PriceCoupon(t, scope.At, "100")
	coupon.UsedTotal, coupon.UsedByUser = 120, 20
	original := m504Amount(t, "99.000001")
	for _, category := range []pb.MarketingCategory{
		pb.MarketingCategory_MARKETING_CATEGORY_NEW, pb.MarketingCategory_MARKETING_CATEGORY_RENEW,
		pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK,
	} {
		current := scope
		current.Category = category
		if !marketingHasBillingPeriod(category) {
			current.Duration = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED
		}
		quote, err := CalculatePackagePrice(current, original, nil, &coupon)
		require.NoError(t, err)
		require.Equal(t, coupon.ID, quote.Coupon.ID)
		require.Equal(t, original.String(), quote.PayableAmount.String())
	}
	wrongPlan := coupon
	wrongPlan.PlanIDs = []uint64{99}
	wrongAction := coupon
	wrongAction.Categories = []pb.MarketingCategory{pb.MarketingCategory_MARKETING_CATEGORY_RENEW}
	disabled := coupon
	disabled.Enabled = false
	ended := coupon
	ended.StartsAt, ended.EndsAt = scope.At.Add(-time.Hour), scope.At
	for _, ineligible := range []PackageCoupon{wrongPlan, wrongAction, disabled, ended} {
		_, err := CalculatePackagePrice(scope, original, nil, &ineligible)
		require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	}
	coupon.PlanIDs = []uint64{scope.PlanID}
	coupon.Categories = []pb.MarketingCategory{scope.Category}
	coupon.TotalLimit = coupon.UsedTotal + 1
	coupon.PerUserLimit = coupon.UsedByUser + 1
	_, err := CalculatePackagePrice(scope, original, nil, &coupon)
	require.NoError(t, err)
	total := coupon
	total.UsedTotal++
	_, err = CalculatePackagePrice(scope, original, nil, &total)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponLimitReached(err), "%v", err)
	coupon.UsedByUser++
	_, err = CalculatePackagePrice(scope, original, nil, &coupon)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponLimitReached(err), "%v", err)
}

func TestM504PriceFloorAndValidation(t *testing.T) {
	// R-PKG-15: fixed discounts floor the payable amount at zero.
	scope := m504PriceContext()
	rule := m504PriceRule(t, scope.At, "80")
	coupon := m504PriceCoupon(t, scope.At, "90")
	coupon.DiscountType = pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_AMOUNT
	coupon.MinAmount = m504Amount(t, "80")
	quote, err := CalculatePackagePrice(scope, m504Amount(t, "100"), []PackageMarketingRule{rule}, &coupon)
	require.NoError(t, err)
	require.Equal(t, "0", quote.PayableAmount.String())
	require.Equal(t, "80", quote.Coupon.Amount.String())
	require.Equal(t, "100", quote.DiscountAmount.String())

	percent := pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT
	for _, value := range []string{"-1", "0", "0.999999", "100.000001"} {
		require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(ValidatePackageDiscount(percent, m504Amount(t, value))))
	}
	_, err = CalculatePackagePrice(scope, m504Amount(t, "-1"), nil, nil)
	require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(err))
	scope.Category = pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK
	_, err = CalculatePackagePrice(scope, m504Amount(t, "1"), nil, nil)
	require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(err), "an upgrade does not select a billing period")
}

func TestM504CouponNormalization(t *testing.T) {
	// U-071: case and surrounding Unicode whitespace share a single stored code.
	for _, value := range []string{" FAKE-K ", "\tfake-k\r", "\u00a0FaKe-\u212a\u00a0"} {
		code, err := NormalizeCouponCode(value)
		require.NoError(t, err)
		require.Equal(t, "FAKE-K", code)
	}
	for _, value := range []string{"", "\t \n", "FAKE\x00CODE", "\xff"} {
		_, err := NormalizeCouponCode(value)
		require.True(t, pb.IsPackageMarketingErrorReasonInvalidRequest(err), "%v", err)
	}
}
