package biz

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/crypto"
)

const (
	packageQuoteConfirmationPurpose = "cdn:package-quote-confirmation:v1"
	maxPackageQuoteConfirmationSize = 256
)

// PackageQuoteScope 绑定客户及所选购买目标 / Bind a quote to its customer and selected purchase target.
type PackageQuoteScope struct {
	UserID        uint32
	Category      pb.MarketingCategory
	PlanID        uint64
	UserPackageID uint64
	PackID        uint64
	Period        pb.PackageBillingPeriod
	CouponCode    string // Canonical code from NormalizeCouponCode, or empty.
}

func (scope PackageQuoteScope) purpose() (string, error) {
	hasPeriod := scope.Period != pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED
	var validTarget bool
	switch scope.Category {
	case pb.MarketingCategory_MARKETING_CATEGORY_NEW:
		validTarget = hasPeriod && ValidNodeID(scope.PlanID) && scope.UserPackageID == 0 && scope.PackID == 0
	case pb.MarketingCategory_MARKETING_CATEGORY_RENEW:
		validTarget = hasPeriod && scope.PlanID == 0 && ValidNodeID(scope.UserPackageID) && scope.PackID == 0
	case pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK:
		validTarget = !hasPeriod && scope.PlanID == 0 && ValidNodeID(scope.UserPackageID) && ValidNodeID(scope.PackID)
	}
	if scope.UserID == 0 || !validTarget || !ValidMarketingDuration(scope.Category, scope.Period) {
		return "", pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐报价范围无效")
	}
	if scope.CouponCode != "" {
		canonical, err := NormalizeCouponCode(scope.CouponCode)
		if err != nil {
			return "", pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐报价优惠码无效").WithCause(err)
		}
		if canonical != scope.CouponCode {
			return "", pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐报价优惠码未规范化")
		}
	}
	return fmt.Sprintf("%s:%d:%d:%d:%d:%d:%d:%s", packageQuoteConfirmationPurpose, scope.UserID, scope.Category,
		scope.PlanID, scope.UserPackageID, scope.PackID, scope.Period, scope.CouponCode), nil
}

func packageQuoteAmountsDigest(quote PackagePriceQuote) [sha256.Size]byte {
	amounts := []string{
		quote.OriginalAmount.Decimal().StringFixed(6),
		quote.Marketing.Amount.Decimal().StringFixed(6),
		quote.AfterMarketingAmount.Decimal().StringFixed(6),
		quote.Coupon.Amount.Decimal().StringFixed(6),
		quote.DiscountAmount.Decimal().StringFixed(6),
		quote.PayableAmount.Decimal().StringFixed(6),
	}
	return sha256.Sum256([]byte(strings.Join(amounts, ":")))
}

// IssuePackageQuote 签发报价确认值 / Issue an authenticated confirmation for the quote (R-PKG-15, U-074).
func IssuePackageQuote(keys *crypto.Keyring, scope PackageQuoteScope, quote PackagePriceQuote) (string, error) {
	purpose, err := scope.purpose()
	if err != nil {
		return "", err
	}
	amounts := packageQuoteAmountsDigest(quote)
	return keys.Seal(purpose, amounts[:])
}

// MatchPackageQuote 核对报价确认值 / Verify the confirmation and report whether all six amounts still match (R-PKG-15, U-074).
func MatchPackageQuote(keys *crypto.Keyring, scope PackageQuoteScope, quote PackagePriceQuote, confirmation string) (bool, error) {
	const invalid = "报价确认无效，请重新获取报价"
	if confirmation == "" || len(confirmation) > maxPackageQuoteConfirmationSize || strings.ContainsAny(confirmation, "\r\n") {
		return false, pb.ErrorPackagePurchaseErrorReasonInvalidConfirmation(invalid)
	}
	purpose, err := scope.purpose()
	if err != nil {
		return false, pb.ErrorPackagePurchaseErrorReasonInvalidConfirmation(invalid).WithCause(err)
	}
	confirmed, err := keys.Open(purpose, confirmation)
	if err != nil {
		return false, pb.ErrorPackagePurchaseErrorReasonInvalidConfirmation(invalid).WithCause(err)
	}
	if len(confirmed) != sha256.Size {
		return false, pb.ErrorPackagePurchaseErrorReasonInvalidConfirmation(invalid)
	}
	amounts := packageQuoteAmountsDigest(quote)
	return bytes.Equal(confirmed, amounts[:]), nil
}
