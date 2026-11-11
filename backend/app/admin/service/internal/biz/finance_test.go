package biz

import (
	"strings"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	"github.com/stretchr/testify/require"
)

func TestM505FinanceAmounts_U070(t *testing.T) {
	for _, value := range []string{"0", "0.000000", "-1", "1.0000000", "1e-6", "1.0000001", "100000000000000", "NaN", ""} {
		_, err := FinanceAmount(value, false)
		require.True(t, pb.IsFinanceErrorReasonInvalidAmount(err), "value %q, error %v", value, err)
	}
	amount, err := FinanceAmount("00000000000001.234567", false)
	require.NoError(t, err)
	require.Equal(t, "1.234567", amount.String())
	amount, err = FinanceAmount("-0.000001", true)
	require.NoError(t, err)
	require.Equal(t, "-0.000001", amount.String())
}

func TestM505PaymentValidation_R_FIN_02_03_06(t *testing.T) {
	const address = "TDYAmdyxXfCJ125Vta6U7ZurFcA7SfWXYg" // synthetic address with no private key
	name, got, err := FinanceWalletFields("  FAKE wallet  ", " "+address+" ")
	require.NoError(t, err)
	require.Equal(t, "FAKE wallet", name)
	require.Equal(t, address, got)
	for _, value := range []string{"", address[:33] + "h", "TEST-ONLY-invalid-address"} {
		_, _, err = FinanceWalletFields("FAKE wallet", value)
		require.True(t, pb.IsFinanceErrorReasonInvalidWallet(err))
	}
	hash, err := FinanceHash(" " + strings.Repeat("AB", 32) + " ")
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("ab", 32), hash)
	for _, value := range []string{"", strings.Repeat("a", 63), strings.Repeat("z", 64), "0x" + hash} {
		_, err = FinanceHash(value)
		require.True(t, pb.IsFinanceErrorReasonInvalidHash(err))
	}
	due, err := money.Parse("1.000001")
	require.NoError(t, err)
	low, err := money.Parse("1")
	require.NoError(t, err)
	require.True(t, pb.IsFinanceErrorReasonHashMismatch(CheckRechargeApproval(hash, strings.Repeat("e", 64), due, due)))
	require.True(t, pb.IsFinanceErrorReasonUnderpaid(CheckRechargeApproval(hash, hash, due, low)))
	require.NoError(t, CheckRechargeApproval(hash, hash, due, due))
	for _, value := range []string{"", " ", "TEST\x00invalid", strings.Repeat("x", 513)} {
		_, err = FinanceReason(value)
		require.True(t, pb.IsFinanceErrorReasonReasonRequired(err))
	}
}
