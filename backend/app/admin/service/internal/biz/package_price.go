package biz

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	"github.com/shopspring/decimal"
)

type PackagePriceContext struct {
	UserGroupID uint64
	PlanID      uint64
	Category    pb.MarketingCategory
	Duration    pb.PackageBillingPeriod
	At          time.Time
}

type PackageMarketingRule struct {
	ID           uint64
	Revision     uint64
	Name         string
	UserGroupIDs []uint64
	Category     pb.MarketingCategory
	Duration     pb.PackageBillingPeriod
	DiscountType pb.MarketingDiscountType
	Value        money.Amount
	StartsAt     time.Time
	EndsAt       time.Time
	Priority     int32
	Enabled      bool
}

type PackageCoupon struct {
	ID           uint64
	Revision     uint64
	Code         string
	Categories   []pb.MarketingCategory
	PlanIDs      []uint64
	DiscountType pb.MarketingDiscountType
	Value        money.Amount
	MinAmount    money.Amount
	TotalLimit   uint64
	PerUserLimit uint64
	UsedTotal    uint64
	UsedByUser   uint64
	StartsAt     time.Time
	EndsAt       time.Time
	Enabled      bool
}

// AppliedPackageDiscount is a value snapshot for the order. Its revision and
// value identify the settings used even if an administrator edits them later.
type AppliedPackageDiscount struct {
	ID           uint64       `json:"id,string"`
	Revision     uint64       `json:"revision,string"`
	Name         string       `json:"name,omitempty"`
	Code         string       `json:"code,omitempty"`
	DiscountType string       `json:"discount_type"`
	Value        money.Amount `json:"value"`
	Amount       money.Amount `json:"amount"`
}

type PackagePriceQuote struct {
	OriginalAmount       money.Amount           `json:"original_amount"`
	AfterMarketingAmount money.Amount           `json:"after_marketing_amount"`
	DiscountAmount       money.Amount           `json:"discount_amount"`
	PayableAmount        money.Amount           `json:"payable_amount"`
	Marketing            AppliedPackageDiscount `json:"marketing,omitzero"`
	Coupon               AppliedPackageDiscount `json:"coupon,omitzero"`
}

func ValidMarketingCategory(category pb.MarketingCategory) bool {
	switch category {
	case pb.MarketingCategory_MARKETING_CATEGORY_NEW, pb.MarketingCategory_MARKETING_CATEGORY_RENEW,
		pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK:
		return true
	default:
		return false
	}
}

func marketingHasBillingPeriod(category pb.MarketingCategory) bool {
	return category == pb.MarketingCategory_MARKETING_CATEGORY_NEW || category == pb.MarketingCategory_MARKETING_CATEGORY_RENEW
}

// ValidMarketingDuration permits a period restriction only for new purchases and renewals.
func ValidMarketingDuration(category pb.MarketingCategory, period pb.PackageBillingPeriod) bool {
	if period == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED {
		return true
	}
	if !marketingHasBillingPeriod(category) {
		return false
	}
	switch period {
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH, pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER,
		pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR:
		return true
	default:
		return false
	}
}

func ValidatePackagePriceContext(scope PackagePriceContext) error {
	if !ValidNodeID(scope.UserGroupID) || !ValidNodeID(scope.PlanID) || scope.At.IsZero() ||
		!ValidMarketingCategory(scope.Category) || !ValidMarketingDuration(scope.Category, scope.Duration) ||
		(marketingHasBillingPeriod(scope.Category) && scope.Duration == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED) {
		return pb.ErrorPackageMarketingErrorReasonInvalidRequest("套餐报价范围无效")
	}
	return nil
}

// NormalizeCouponCode uses the same case-equivalence relation as strings.EqualFold.
// The smallest rune in each fold class makes ASCII codes uppercase in storage.
func NormalizeCouponCode(raw string) (string, error) {
	code := strings.TrimSpace(raw)
	if code == "" || len(code) > 128 || !utf8.ValidString(code) || strings.ContainsRune(code, 0) {
		return "", pb.ErrorPackageMarketingErrorReasonInvalidRequest("优惠码必须为 1 到 128 字节的有效文本")
	}
	var canonical strings.Builder
	canonical.Grow(len(code))
	for _, r := range code {
		first := r
		for folded := unicode.SimpleFold(r); folded != r; folded = unicode.SimpleFold(folded) {
			first = min(first, folded)
		}
		canonical.WriteRune(first)
	}
	return canonical.String(), nil
}

func ValidatePackageDiscount(kind pb.MarketingDiscountType, amount money.Amount) error {
	value := amount.Decimal()
	switch kind {
	case pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT:
		if value.LessThan(decimal.NewFromInt(1)) || value.GreaterThan(decimal.NewFromInt(100)) {
			return pb.ErrorPackageMarketingErrorReasonInvalidRequest("应付百分比须在 1 到 100 之间")
		}
	case pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_AMOUNT:
		if value.IsNegative() {
			return pb.ErrorPackageMarketingErrorReasonInvalidRequest("优惠金额须为非负数")
		}
	default:
		return pb.ErrorPackageMarketingErrorReasonInvalidRequest("请选择有效的优惠类型")
	}
	return nil
}

func packagePriceInWindow(at, start, end time.Time) bool {
	return !at.Before(start) && at.Before(end)
}

func (r PackageMarketingRule) applies(scope PackagePriceContext) bool {
	return r.Enabled && r.Category == scope.Category && packagePriceInWindow(scope.At, r.StartsAt, r.EndsAt) &&
		(r.Duration == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED || r.Duration == scope.Duration) &&
		(len(r.UserGroupIDs) == 0 || slices.Contains(r.UserGroupIDs, scope.UserGroupID))
}

func selectPackageMarketingRule(scope PackagePriceContext, rules []PackageMarketingRule) *PackageMarketingRule {
	var best *PackageMarketingRule
	for i := range rules {
		rule := &rules[i]
		if rule.applies(scope) && (best == nil || rule.Priority > best.Priority ||
			(rule.Priority == best.Priority && rule.ID > best.ID)) {
			best = rule
		}
	}
	return best
}

func (c PackageCoupon) CheckCapacity() error {
	if (c.TotalLimit != 0 && c.UsedTotal >= c.TotalLimit) ||
		(c.PerUserLimit != 0 && c.UsedByUser >= c.PerUserLimit) {
		return pb.ErrorPackageMarketingErrorReasonCouponLimitReached("优惠码使用次数已达上限")
	}
	return nil
}

func (c PackageCoupon) checkEligibility(scope PackagePriceContext, price money.Amount) error {
	if !c.Enabled || !packagePriceInWindow(scope.At, c.StartsAt, c.EndsAt) ||
		(len(c.Categories) != 0 && !slices.Contains(c.Categories, scope.Category)) || !PackAppliesToPlan(scope.PlanID, c.PlanIDs) {
		return pb.ErrorPackageMarketingErrorReasonCouponUnavailable("优惠码无效或不适用于本次购买")
	}
	if price.Decimal().LessThan(c.MinAmount.Decimal()) {
		return pb.ErrorPackageMarketingErrorReasonCouponMinAmount("营销折扣后的应付金额未达到优惠码门槛")
	}
	return c.CheckCapacity()
}

func applyPackageDiscount(price money.Amount, kind pb.MarketingDiscountType, value money.Amount) (money.Amount, money.Amount, error) {
	if err := ValidatePackageDiscount(kind, value); err != nil {
		return money.Amount{}, money.Amount{}, err
	}
	before := price.Decimal()
	discounted := before.Sub(value.Decimal())
	if kind == pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_PERCENT {
		discounted = before.Mul(value.Decimal()).Shift(-2)
	}
	after := decimal.Min(before, decimal.Max(discounted, decimal.Zero)).Round(6)
	payable, err := money.FromDecimal(after)
	if err != nil {
		return money.Amount{}, money.Amount{}, err
	}
	discount, err := money.FromDecimal(before.Sub(after))
	return payable, discount, err
}

// CalculatePackagePrice applies R-PKG-15 and U-071/U-072 in exact decimal
// arithmetic. A non-nil coupon is an explicit request and must be eligible.
func CalculatePackagePrice(scope PackagePriceContext, original money.Amount, rules []PackageMarketingRule, coupon *PackageCoupon) (PackagePriceQuote, error) {
	if err := ValidatePackagePriceContext(scope); err != nil {
		return PackagePriceQuote{}, err
	}
	if original.Decimal().IsNegative() {
		return PackagePriceQuote{}, pb.ErrorPackageMarketingErrorReasonInvalidRequest("原价须为非负金额")
	}
	result := PackagePriceQuote{OriginalAmount: original, AfterMarketingAmount: original, PayableAmount: original}
	if rule := selectPackageMarketingRule(scope, rules); rule != nil {
		after, discount, err := applyPackageDiscount(original, rule.DiscountType, rule.Value)
		if err != nil {
			return PackagePriceQuote{}, err
		}
		result.AfterMarketingAmount = after
		result.PayableAmount = after
		result.Marketing = AppliedPackageDiscount{ID: rule.ID, Revision: rule.Revision, Name: rule.Name,
			DiscountType: rule.DiscountType.String(), Value: rule.Value, Amount: discount}
	}
	if coupon != nil {
		if err := coupon.checkEligibility(scope, result.AfterMarketingAmount); err != nil {
			return PackagePriceQuote{}, err
		}
		after, discount, err := applyPackageDiscount(result.AfterMarketingAmount, coupon.DiscountType, coupon.Value)
		if err != nil {
			return PackagePriceQuote{}, err
		}
		result.PayableAmount = after
		result.Coupon = AppliedPackageDiscount{ID: coupon.ID, Revision: coupon.Revision, Code: coupon.Code,
			DiscountType: coupon.DiscountType.String(), Value: coupon.Value, Amount: discount}
	}
	discount, err := money.FromDecimal(original.Decimal().Sub(result.PayableAmount.Decimal()))
	if err != nil {
		return PackagePriceQuote{}, err
	}
	result.DiscountAmount = discount
	return result, nil
}
