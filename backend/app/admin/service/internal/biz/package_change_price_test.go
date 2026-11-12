package biz

import (
	"testing"
	"time"

	"cdn-go/pkg/money"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

func changeTestAmount(t *testing.T, raw string) money.Amount {
	t.Helper()
	amount, err := money.Parse(raw)
	require.NoError(t, err)
	return amount
}

func changeTestPrice(t *testing.T, raw string) *money.Amount {
	t.Helper()
	amount := changeTestAmount(t, raw)
	return &amount
}

// R-PKG-18 / U-084: quantize the two displayed totals before computing the
// difference. The exact difference in this example would round to zero.
func TestM511PackageChangeRoundsTotalsSeparately(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	end := now.AddDate(0, 0, 30)
	quote, err := CalculatePackageChangeQuote(PackageChangeQuoteInput{
		Now: now, ExpiresAt: end,
		Terms:  []PackageChangeTerm{{ID: 1, StartsAt: now, EndsAt: end, Amount: changeTestAmount(t, "10.004"), Period: changeMonth}},
		Prices: PackagePrices{Month: changeTestPrice(t, "10.005")},
	})
	require.NoError(t, err)
	require.Equal(t, "10", quote.RemainingValue.String())
	require.Equal(t, "10.01", quote.NewCost.String())
	require.Equal(t, "0.01", quote.Difference.String())
	require.Equal(t, "0.01", quote.ChargedAmount.String())
	require.Equal(t, "0", quote.RefundedAmount.String())
	require.Equal(t, "10.01", quote.TermAmount.String())
}

func TestM511PackageChangeKeepsExactTermAndDailyRatios(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 700000000, time.UTC)
	boundary := now.AddDate(0, 0, 1)
	end := now.AddDate(0, 0, 3)
	quote, err := CalculatePackageChangeQuote(PackageChangeQuoteInput{
		Now: now, ExpiresAt: end,
		Terms: []PackageChangeTerm{
			{ID: 1, StartsAt: now.AddDate(0, 0, -1), EndsAt: boundary, Amount: changeTestAmount(t, "0.008"), Period: changeMonth},
			{ID: 2, StartsAt: boundary, EndsAt: end, Amount: changeTestAmount(t, "0.004"), Period: changeMonth},
		},
		Prices: PackagePrices{Month: changeTestPrice(t, "0.11")},
	})
	require.NoError(t, err)
	require.Equal(t, "0.01", quote.RemainingValue.String(), "round the sum of 0.004 + 0.004")
	require.Equal(t, "0.01", quote.NewCost.String(), "keep the target rate 0.11/30 until multiplying by three days")

	// Persisted terms may begin and end within a second. Exact elapsed time
	// preserves a half-cent at the rounding boundary.
	quote, err = CalculatePackageChangeQuote(PackageChangeQuoteInput{
		Now: now, ExpiresAt: now.Add(400 * time.Millisecond),
		Terms: []PackageChangeTerm{{ID: 3, StartsAt: now.Add(-400 * time.Millisecond), EndsAt: now.Add(400 * time.Millisecond),
			Amount: changeTestAmount(t, "0.01"), Period: changeMonth}},
		Prices: PackagePrices{Month: changeTestPrice(t, "0")},
	})
	require.NoError(t, err)
	require.Equal(t, "0.01", quote.RefundedAmount.String())
}

func TestM511PackageChangeCalendarTermUsesActualLength(t *testing.T) {
	start := time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)
	end, err := PackageCalendarEnd(start, changeMonth, time.UTC)
	require.NoError(t, err)
	quote, err := CalculatePackageChangeQuote(PackageChangeQuoteInput{
		Now: start.AddDate(0, 0, 14), ExpiresAt: end,
		Terms:  []PackageChangeTerm{{ID: 1, StartsAt: start, EndsAt: end, Amount: changeTestAmount(t, "28"), Period: changeMonth}},
		Prices: PackagePrices{Month: changeTestPrice(t, "30")},
	})
	require.NoError(t, err)
	require.Equal(t, "14", quote.RemainingValue.String(), "the saved February term has 28 actual days")
	require.Equal(t, "14", quote.NewCost.String(), "the selected month still uses 30 nominal days")
}

// U-084: the newest nominal term can be prepaid and start in the future.
// Gifts extend the instance but have no nominal period or prepaid value.
func TestM511PackageChangeUsesLatestOpenNominalTerm(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	startFuture, startGift, end := now.AddDate(0, 0, 20), now.AddDate(0, 0, 110), now.AddDate(0, 0, 112)
	closed := now.Add(-time.Second)
	input := PackageChangeQuoteInput{
		Now: now, ExpiresAt: end,
		Terms: []PackageChangeTerm{
			{ID: 10, StartsAt: now.AddDate(0, 0, -10), EndsAt: startFuture, Amount: changeTestAmount(t, "30"), Period: changeMonth},
			{ID: 40, StartsAt: startGift, EndsAt: end, Amount: changeTestAmount(t, "700"), Period: changeYear, ClosedAt: &closed},
			{ID: 30, StartsAt: startGift, EndsAt: end},
			{ID: 5, StartsAt: now.AddDate(0, 0, -20), EndsAt: now, Amount: changeTestAmount(t, "500"), Period: changeYear},
			{ID: 20, StartsAt: startFuture, EndsAt: startGift, Amount: changeTestAmount(t, "90"), Period: changeQuarter},
		},
		Prices: PackagePrices{Month: changeTestPrice(t, "15"), Quarter: changeTestPrice(t, "180"), Year: changeTestPrice(t, "365")},
	}
	quote, err := CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	require.Equal(t, changeQuarter, quote.Period)
	require.EqualValues(t, 90, quote.NominalDays)
	require.EqualValues(t, 20, quote.BasisTermID)
	require.Equal(t, "110", quote.RemainingValue.String())
	require.Equal(t, "224", quote.NewCost.String())
	require.Equal(t, "114", quote.ChargedAmount.String())
	require.Len(t, quote.Terms, 3)
	require.EqualValues(t, 30, quote.Terms[0].ID)
	require.EqualValues(t, 20, quote.Terms[1].ID)
	require.EqualValues(t, 10, quote.Terms[2].ID)

	// Equal starts use the larger immutable term ID as the nominal basis.
	input.Terms = append(input.Terms, PackageChangeTerm{ID: 21, StartsAt: startFuture, EndsAt: startGift, Period: changeYear})
	quote, err = CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	require.Equal(t, changeYear, quote.Period)
	require.EqualValues(t, 21, quote.BasisTermID)
	require.EqualValues(t, 365, quote.NominalDays)
	require.Equal(t, "112", quote.NewCost.String())
}

func TestM511PackageChangePriceFallbackAndExplicitZero(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	end := now.AddDate(0, 0, 15)
	input := PackageChangeQuoteInput{
		Now: now, ExpiresAt: end,
		Terms:  []PackageChangeTerm{{ID: 1, StartsAt: now, EndsAt: end, Amount: changeTestAmount(t, "12"), Period: changeQuarter}},
		Prices: PackagePrices{Month: changeTestPrice(t, "0"), Year: changeTestPrice(t, "365")},
		Waive:  true,
	}
	require.True(t, PackageChangeHasPrice(input.Prices))
	quote, err := CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	require.Equal(t, changeMonth, quote.Period, "use the first listed price when the current quarter is absent")
	require.Equal(t, "0", quote.NewCost.String())
	require.Equal(t, "12", quote.RefundedAmount.String())

	input.Terms = []PackageChangeTerm{{ID: 2, StartsAt: now, EndsAt: end}}
	input.Prices = PackagePrices{Quarter: changeTestPrice(t, "90"), Year: changeTestPrice(t, "365")}
	quote, err = CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	require.Zero(t, quote.BasisTermID)
	require.Equal(t, changeQuarter, quote.Period, "no nominal term uses the first listed period")
	require.Equal(t, "15", quote.NewCost.String())

	input.Prices = PackagePrices{}
	require.False(t, PackageChangeHasPrice(input.Prices))
	_, err = CalculatePackageChangeQuote(input)
	require.Equal(t, "PACKAGE_CHANGE_TARGET_UNPRICED", kerrors.Reason(err))
}

// R-PKG-19: revalue the new term, including any waived difference. Older
// closed terms do not contribute, and a downgrade refunds even when waived.
func TestM511PackageChangeConsecutiveSettlement(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	end := now.AddDate(0, 0, 30)
	prior := PackageChangeTerm{ID: 1, StartsAt: now, EndsAt: end, Amount: changeTestAmount(t, "30"), Period: changeMonth}
	for _, vector := range []struct {
		name                         string
		waive                        bool
		charge, term, remain, refund string
	}{
		{"collected", false, "30", "60", "30", "20"},
		{"waived", true, "0", "30", "15", "5"},
	} {
		t.Run(vector.name, func(t *testing.T) {
			first, err := CalculatePackageChangeQuote(PackageChangeQuoteInput{
				Now: now, ExpiresAt: end, Terms: []PackageChangeTerm{prior},
				Prices: PackagePrices{Quarter: changeTestPrice(t, "180")}, Waive: vector.waive,
			})
			require.NoError(t, err)
			require.Equal(t, changeQuarter, first.Period)
			require.Equal(t, "30", first.Difference.String())
			require.Equal(t, vector.charge, first.ChargedAmount.String())
			require.Equal(t, vector.term, first.TermAmount.String())
			previous := prior
			previous.ClosedAt = &first.CalculatedAt
			second, err := CalculatePackageChangeQuote(PackageChangeQuoteInput{
				Now: now.AddDate(0, 0, 15), ExpiresAt: end, Waive: true,
				Terms: []PackageChangeTerm{previous, {
					ID: 2, StartsAt: first.CalculatedAt, EndsAt: end, Amount: first.TermAmount, Period: first.Period,
				}},
				Prices: PackagePrices{Month: changeTestPrice(t, "60"), Quarter: changeTestPrice(t, "60")},
			})
			require.NoError(t, err)
			require.Equal(t, changeQuarter, second.Period)
			require.Equal(t, vector.remain, second.RemainingValue.String())
			require.Equal(t, "10", second.NewCost.String())
			require.Equal(t, "0", second.ChargedAmount.String())
			require.Equal(t, vector.refund, second.RefundedAmount.String())
			require.Equal(t, "10", second.TermAmount.String())
			require.True(t, second.ExpiresAt.Equal(end))
		})
	}
}
