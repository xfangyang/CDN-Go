package biz

import (
	"bytes"
	"strings"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/crypto"

	"github.com/stretchr/testify/require"
)

func m506QuoteKeyring(t *testing.T) *crypto.Keyring {
	t.Helper()
	keys, err := crypto.NewKeyring("test-m506", map[string][]byte{"test-m506": bytes.Repeat([]byte{1}, 32)})
	require.NoError(t, err)
	return keys
}

func m506NewQuoteScope() PackageQuoteScope {
	return PackageQuoteScope{
		UserID:     3,
		Category:   pb.MarketingCategory_MARKETING_CATEGORY_NEW,
		PlanID:     42,
		Period:     pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		CouponCode: "FAKE-COUPON",
	}
}

func TestM506QuoteConfirmationChecksEveryAmount(t *testing.T) {
	// R-PKG-15/U-074: any six-place amount change requires renewed confirmation.
	keys := m506QuoteKeyring(t)
	scope := m506NewQuoteScope()
	quote := PackagePriceQuote{
		OriginalAmount:       m504Amount(t, "12.000000"),
		AfterMarketingAmount: m504Amount(t, "10.00"),
		DiscountAmount:       m504Amount(t, "3.000"),
		PayableAmount:        m504Amount(t, "9"),
		Marketing:            AppliedPackageDiscount{ID: 7, Revision: 3, Amount: m504Amount(t, "2")},
		Coupon:               AppliedPackageDiscount{ID: 8, Revision: 5, Amount: m504Amount(t, "1")},
	}
	confirmation, err := IssuePackageQuote(keys, scope, quote)
	require.NoError(t, err)
	require.NotEmpty(t, confirmation)

	updated := quote
	updated.Marketing.ID = 99
	updated.Marketing.Name = "FAKE renamed marketing rule"
	updated.Marketing.Value = m504Amount(t, "80")
	updated.Coupon.Revision++
	updated.OriginalAmount = m504Amount(t, "12")
	matched, err := MatchPackageQuote(keys, scope, updated, confirmation)
	require.NoError(t, err)
	require.True(t, matched)

	oneMicro := m504Amount(t, "0.000001")
	changes := []struct {
		name  string
		apply func(*PackagePriceQuote)
	}{
		{"original amount", func(q *PackagePriceQuote) { q.OriginalAmount = m504Amount(t, "12.000001") }},
		{"marketing discount", func(q *PackagePriceQuote) { q.Marketing.Amount = m504Amount(t, "2.000001") }},
		{"after marketing", func(q *PackagePriceQuote) { q.AfterMarketingAmount = m504Amount(t, "10.000001") }},
		{"coupon discount", func(q *PackagePriceQuote) { q.Coupon.Amount = m504Amount(t, "1.000001") }},
		{"total discount", func(q *PackagePriceQuote) { q.DiscountAmount = m504Amount(t, "3.000001") }},
		{"higher payable", func(q *PackagePriceQuote) { q.PayableAmount = m504Amount(t, "9.000001") }},
		{"lower payable", func(q *PackagePriceQuote) { q.PayableAmount = m504Amount(t, "8.999999") }},
		{"same payable with different discounts", func(q *PackagePriceQuote) {
			q.Marketing.Amount = m504Amount(t, "2.000001")
			q.AfterMarketingAmount = m504Amount(t, "9.999999")
			q.Coupon.Amount = m504Amount(t, "0.999999")
		}},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			updated := quote
			change.apply(&updated)
			matched, err := MatchPackageQuote(keys, scope, updated, confirmation)
			require.NoError(t, err)
			require.False(t, matched)
		})
	}

	free := PackagePriceQuote{}
	freeConfirmation, err := IssuePackageQuote(keys, scope, free)
	require.NoError(t, err)
	matched, err = MatchPackageQuote(keys, scope, free, freeConfirmation)
	require.NoError(t, err)
	require.True(t, matched)
	free.PayableAmount = oneMicro
	matched, err = MatchPackageQuote(keys, scope, free, freeConfirmation)
	require.NoError(t, err)
	require.False(t, matched)
}

func TestM506QuoteConfirmationBindsPurchaseScope(t *testing.T) {
	// U-074: confirmations apply to the selected customer, action, IDs, period and coupon.
	keys := m506QuoteKeyring(t)
	newScope := m506NewQuoteScope()
	renew := newScope
	renew.Category = pb.MarketingCategory_MARKETING_CATEGORY_RENEW
	renew.PlanID = 0
	renew.UserPackageID = 42
	upgrade := renew
	upgrade.Category = pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK
	upgrade.Period = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED
	upgrade.PackID = 17
	traffic := upgrade
	traffic.Category = pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK
	scopes := []PackageQuoteScope{newScope, renew, upgrade, traffic}
	quote := PackagePriceQuote{}
	for _, scope := range scopes {
		t.Run(scope.Category.String(), func(t *testing.T) {
			confirmation, err := IssuePackageQuote(keys, scope, quote)
			require.NoError(t, err)
			matched, err := MatchPackageQuote(keys, scope, quote, confirmation)
			require.NoError(t, err)
			require.True(t, matched)
			otherUser, otherCoupon, noCoupon, otherTarget := scope, scope, scope, scope
			otherUser.UserID++
			otherCoupon.CouponCode = "FAKE-OTHER-COUPON"
			noCoupon.CouponCode = ""
			if scope.PlanID != 0 {
				otherTarget.PlanID++
			} else {
				otherTarget.UserPackageID++
			}
			mismatches := []PackageQuoteScope{otherUser, otherCoupon, noCoupon, otherTarget}
			if scope.PackID != 0 {
				otherPack := scope
				otherPack.PackID++
				mismatches = append(mismatches, otherPack)
			} else {
				otherPeriod := scope
				otherPeriod.Period = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER
				mismatches = append(mismatches, otherPeriod)
			}
			for _, otherAction := range scopes {
				if otherAction.Category != scope.Category {
					mismatches = append(mismatches, otherAction)
				}
			}
			for _, mismatch := range mismatches {
				matched, err = MatchPackageQuote(keys, mismatch, quote, confirmation)
				require.False(t, matched)
				require.True(t, pb.IsPackagePurchaseErrorReasonInvalidConfirmation(err), "%v", err)
			}
		})
	}
}

func TestM506QuoteConfirmationRejectsInvalidValues(t *testing.T) {
	// U-074: missing, malformed, modified and foreign-purpose confirmations are rejected.
	keys := m506QuoteKeyring(t)
	scope := m506NewQuoteScope()
	scope.CouponCode = ""
	quote := PackagePriceQuote{}
	confirmation, err := IssuePackageQuote(keys, scope, quote)
	require.NoError(t, err)
	foreign, err := keys.Seal("test-only:foreign-purpose", []byte("TEST ONLY"))
	require.NoError(t, err)
	purpose, err := scope.purpose()
	require.NoError(t, err)
	malformedPayload, err := keys.Seal(purpose, []byte("TEST ONLY"))
	require.NoError(t, err)
	for _, value := range []string{
		"", "TEST ONLY invalid confirmation", strings.Repeat("X", maxPackageQuoteConfirmationSize+1),
		confirmation[:len(confirmation)-1], confirmation[:len(confirmation)-2] + "\n" + confirmation[len(confirmation)-2:],
		foreign, malformedPayload,
	} {
		matched, err := MatchPackageQuote(keys, scope, quote, value)
		require.False(t, matched)
		require.True(t, pb.IsPackagePurchaseErrorReasonInvalidConfirmation(err), "%v", err)
	}
	rotated, err := crypto.NewKeyring("test-m506-next", map[string][]byte{
		"test-m506":      bytes.Repeat([]byte{1}, 32),
		"test-m506-next": bytes.Repeat([]byte{2}, 32),
	})
	require.NoError(t, err)
	matched, err := MatchPackageQuote(rotated, scope, quote, confirmation)
	require.NoError(t, err)
	require.True(t, matched)
	matched, err = MatchPackageQuote(nil, scope, quote, confirmation)
	require.False(t, matched)
	require.True(t, pb.IsPackagePurchaseErrorReasonInvalidConfirmation(err), "%v", err)

	_, err = IssuePackageQuote(nil, scope, quote)
	require.Error(t, err)
	withExtraTarget := scope
	withExtraTarget.UserPackageID = 42
	_, err = IssuePackageQuote(keys, withExtraTarget, quote)
	require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
	withRawCoupon := scope
	withRawCoupon.CouponCode = " fake-coupon "
	_, err = IssuePackageQuote(keys, withRawCoupon, quote)
	require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
}
