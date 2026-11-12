package biz

import (
	"bytes"
	"testing"
	"time"

	"cdn-go/pkg/crypto"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// U-084: the transaction's fresh quote must match every approved amount and
// binding, even when the net difference happens to stay the same.
func TestM511PackageChangeConfirmationRecomputesQuote(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	end := now.AddDate(0, 0, 30)
	input := PackageChangeQuoteInput{
		Now: now, ExpiresAt: end,
		Terms:  []PackageChangeTerm{{ID: 1, StartsAt: now, EndsAt: end, Amount: changeTestAmount(t, "30"), Period: changeMonth}},
		Prices: PackagePrices{Month: changeTestPrice(t, "30")},
	}
	quote, err := CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	keys, err := crypto.NewKeyring("test-only", map[string][]byte{"test-only": bytes.Repeat([]byte{0x51}, 32)})
	require.NoError(t, err)
	scope := PackageChangeQuoteScope{OperatorID: 3, UserPackageID: 8, Revision: 9, TargetPlanID: 11, TargetRevision: 1}
	token, err := IssuePackageChangeConfirmation(keys, scope, quote)
	require.NoError(t, err)

	input.Now = now.Add(time.Second)
	next, err := CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	require.False(t, next.CalculatedAt.Equal(quote.CalculatedAt))
	match, err := MatchPackageChangeConfirmation(keys, scope, next, token)
	require.NoError(t, err)
	require.True(t, match, "elapsed time alone does not invalidate approved cents")

	input.Now = now.Add(12 * time.Hour)
	repriced, err := CalculatePackageChangeQuote(input)
	require.NoError(t, err)
	require.Equal(t, quote.Difference.String(), repriced.Difference.String())
	require.Equal(t, "29.5", repriced.RemainingValue.String())
	match, err = MatchPackageChangeConfirmation(keys, scope, repriced, token)
	require.NoError(t, err)
	require.False(t, match, "both displayed totals changed")
	newToken, err := IssuePackageChangeConfirmation(keys, scope, repriced)
	require.NoError(t, err)
	match, err = MatchPackageChangeConfirmation(keys, scope, repriced, newToken)
	require.NoError(t, err)
	require.True(t, match)

	for _, changed := range []PackageChangeQuoteScope{
		{OperatorID: 4, UserPackageID: 8, Revision: 9, TargetPlanID: 11, TargetRevision: 1},
		{OperatorID: 3, UserPackageID: 6, Revision: 9, TargetPlanID: 11, TargetRevision: 1},
		{OperatorID: 3, UserPackageID: 8, Revision: 10, TargetPlanID: 11, TargetRevision: 1},
		{OperatorID: 3, UserPackageID: 8, Revision: 9, TargetPlanID: 12, TargetRevision: 1},
		{OperatorID: 3, UserPackageID: 8, Revision: 9, TargetPlanID: 11, TargetRevision: 2},
	} {
		match, err := MatchPackageChangeConfirmation(keys, changed, quote, token)
		require.NoError(t, err)
		require.False(t, match, "valid token with a changed binding needs a new quote")
	}
	changedPeriod := quote
	changedPeriod.Period = changeQuarter
	changedWaiver := quote
	changedWaiver.Waived = true
	for _, changed := range []PackageChangeQuote{changedPeriod, changedWaiver} {
		match, err := MatchPackageChangeConfirmation(keys, scope, changed, token)
		require.NoError(t, err)
		require.False(t, match)
	}
	match, err = MatchPackageChangeConfirmation(keys, scope, quote, token+"x")
	require.Equal(t, "PACKAGE_CHANGE_INVALID_CONFIRMATION", kerrors.Reason(err))
	require.False(t, match)
}
