package biz

import (
	"cmp"
	"math/big"
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	changeMonth   = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH
	changeQuarter = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER
	changeYear    = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR
)

type PackageChangeTerm struct {
	ID       uint64       `json:"id,string"`
	StartsAt time.Time    `json:"startsAt"`
	EndsAt   time.Time    `json:"endsAt"`
	ClosedAt *time.Time   `json:"closedAt,omitempty"`
	Amount   money.Amount `json:"amount"`
	// Period comes from the linked immutable order. A manual grant has no nominal period.
	Period pb.PackageBillingPeriod `json:"period"`
}

type PackageChangeQuoteInput struct {
	Now       time.Time
	ExpiresAt time.Time
	Terms     []PackageChangeTerm
	Prices    PackagePrices
	Waive     bool
}

type PackageChangeQuote struct {
	CalculatedAt   time.Time               `json:"calculatedAt"`
	ExpiresAt      time.Time               `json:"expiresAt"`
	Period         pb.PackageBillingPeriod `json:"period"`
	PeriodPrice    money.Amount            `json:"periodPrice"`
	NominalDays    int64                   `json:"nominalDays"`
	BasisTermID    uint64                  `json:"basisTermId,string,omitempty"`
	Terms          []PackageChangeTerm     `json:"terms"` // Open terms used in the quote and closed on settlement.
	Waived         bool                    `json:"waived"`
	RemainingValue money.Amount            `json:"remainingValue"`
	NewCost        money.Amount            `json:"newCost"`
	Difference     money.Amount            `json:"difference"`
	ChargedAmount  money.Amount            `json:"chargedAmount"`
	RefundedAmount money.Amount            `json:"refundedAmount"`
	TermAmount     money.Amount            `json:"termAmount"`
}

// CalculatePackageChangeQuote uses elapsed time for every term and nominal days
// for the target rate. Retain the input terms and rate for the order's audit.
// R-PKG-18/19 / U-084：剩余价值和目标费用分别舍入到分后再求差额。
func CalculatePackageChangeQuote(input PackageChangeQuoteInput) (PackageChangeQuote, error) {
	if !input.ExpiresAt.After(input.Now) || !validChangeTime(input.Now) || !validChangeTime(input.ExpiresAt) {
		return PackageChangeQuote{}, packageChangeInvalidRequest()
	}
	quote := PackageChangeQuote{CalculatedAt: input.Now.UTC(), ExpiresAt: input.ExpiresAt.UTC(), Waived: input.Waive}
	remaining := new(big.Rat)
	for _, term := range input.Terms {
		if term.ClosedAt != nil || !term.EndsAt.After(input.Now) {
			continue
		}
		if !validChangeTerm(term) {
			return PackageChangeQuote{}, kerrors.InternalServer("PACKAGE_CHANGE_INVALID_TERM", "套餐计费期记录无效")
		}
		start := term.StartsAt
		if input.Now.After(start) {
			start = input.Now
		}
		ratio := new(big.Rat).SetFrac(changeElapsed(start, term.EndsAt), changeElapsed(term.StartsAt, term.EndsAt))
		remaining.Add(remaining, ratio.Mul(ratio, term.Amount.Decimal().Rat()))
		term.StartsAt, term.EndsAt = term.StartsAt.UTC(), term.EndsAt.UTC()
		quote.Terms = append(quote.Terms, term)
	}
	slices.SortFunc(quote.Terms, func(a, b PackageChangeTerm) int {
		if order := b.StartsAt.Compare(a.StartsAt); order != 0 {
			return order
		}
		return cmp.Compare(b.ID, a.ID)
	})
	var preferred pb.PackageBillingPeriod
	for _, term := range quote.Terms {
		if term.Period != pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED {
			preferred, quote.BasisTermID = term.Period, term.ID
			break
		}
	}
	period, price, err := packageChangePrice(input.Prices, preferred)
	if err != nil {
		return PackageChangeQuote{}, err
	}
	quote.Period, quote.PeriodPrice, quote.NominalDays = period, price, changeNominalDays(period)
	span := changeElapsed(input.Now, input.ExpiresAt)
	nominal := big.NewInt(quote.NominalDays * 86400 * int64(time.Second))
	target := new(big.Rat).SetFrac(span, nominal)
	target.Mul(target, price.Decimal().Rat())
	if err := quote.settle(remaining, target); err != nil {
		return PackageChangeQuote{}, err
	}
	return quote, nil
}

// PackageChangeHasPrice lets the target list exclude plans with all periods
// unpriced. A configured zero price is still a priced period. / U-084。
func PackageChangeHasPrice(prices PackagePrices) bool {
	return prices.Month != nil || prices.Quarter != nil || prices.Year != nil
}

func packageChangePrice(prices PackagePrices, preferred pb.PackageBillingPeriod) (pb.PackageBillingPeriod, money.Amount, error) {
	var period pb.PackageBillingPeriod
	var price *money.Amount
	for _, candidate := range []struct {
		period pb.PackageBillingPeriod
		price  *money.Amount
	}{{changeMonth, prices.Month}, {changeQuarter, prices.Quarter}, {changeYear, prices.Year}} {
		if candidate.price == nil {
			continue
		}
		if candidate.period == preferred {
			period, price = candidate.period, candidate.price
			break
		}
		if price == nil {
			period, price = candidate.period, candidate.price
		}
	}
	if price == nil {
		return 0, money.Amount{}, kerrors.Conflict("PACKAGE_CHANGE_TARGET_UNPRICED", "目标套餐没有可用于变更的定价周期")
	}
	if price.Decimal().IsNegative() {
		return 0, money.Amount{}, packageChangeInvalidRequest()
	}
	return period, *price, nil
}

func changeNominalDays(period pb.PackageBillingPeriod) int64 {
	switch period {
	case changeMonth:
		return 30
	case changeQuarter:
		return 90
	case changeYear:
		return 365
	default:
		return 0
	}
}

func validChangeTerm(term PackageChangeTerm) bool {
	return ValidNodeID(term.ID) && validChangeTime(term.StartsAt) && validChangeTime(term.EndsAt) &&
		term.EndsAt.After(term.StartsAt) && !term.Amount.Decimal().IsNegative() &&
		(term.Period == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED || changeNominalDays(term.Period) != 0)
}

func validChangeTime(at time.Time) bool {
	return !at.IsZero() && timestamppb.New(at).CheckValid() == nil
}

// Exact elapsed nanoseconds also cover terms longer than time.Duration.
func changeElapsed(start, end time.Time) *big.Int {
	seconds := big.NewInt(end.Unix() - start.Unix())
	nanos := seconds.Mul(seconds, big.NewInt(int64(time.Second)))
	return nanos.Add(nanos, big.NewInt(int64(end.Nanosecond()-start.Nanosecond())))
}

func (q *PackageChangeQuote) settle(remaining, target *big.Rat) error {
	var err error
	q.RemainingValue, err = money.Parse(remaining.FloatString(2))
	if err != nil {
		return packageChangeAmountOutOfRange(err)
	}
	q.NewCost, err = money.Parse(target.FloatString(2))
	if err != nil {
		return packageChangeAmountOutOfRange(err)
	}
	difference := q.NewCost.Decimal().Sub(q.RemainingValue.Decimal())
	q.Difference, err = money.FromDecimal(difference)
	if err != nil {
		return packageChangeAmountOutOfRange(err)
	}
	q.TermAmount = q.NewCost
	if difference.IsNegative() {
		q.RefundedAmount, err = money.FromDecimal(difference.Abs())
	} else if q.Waived {
		q.TermAmount = q.RemainingValue
	} else {
		q.ChargedAmount = q.Difference
	}
	if err != nil {
		return packageChangeAmountOutOfRange(err)
	}
	return nil
}

func packageChangeAmountOutOfRange(err error) error {
	return kerrors.Conflict("PACKAGE_CHANGE_AMOUNT_OUT_OF_RANGE", "套餐变更金额超出存储范围").WithCause(err)
}
