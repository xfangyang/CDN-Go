package money

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

// M0-04：十进制计算与传输不经过 float64 / Exact decimal calculations and wire values never pass through float64.
func TestM004AmountExactRoundTrip(t *testing.T) {
	a, err := Parse("0.1")
	require.NoError(t, err)
	b, err := Parse("0.2")
	require.NoError(t, err)
	sum, err := FromDecimal(a.Decimal().Add(b.Decimal()))
	require.NoError(t, err)
	require.Equal(t, "0.3", sum.String())
	for _, input := range []string{"12.50", "99999999999999.999999", "-99999999999999.999999", "0.000001", "0"} {
		amount, parseErr := Parse(input)
		require.NoError(t, parseErr)
		encoded, marshalErr := json.Marshal(amount)
		require.NoError(t, marshalErr)
		require.Equal(t, byte('"'), encoded[0])
		var result Amount
		require.NoError(t, json.Unmarshal(encoded, &result))
		require.Equal(t, amount.String(), result.String())
		value, valueErr := amount.Value()
		require.NoError(t, valueErr)
		require.NoError(t, result.Scan(value))
		require.Equal(t, amount.String(), result.String())
		require.NoError(t, result.Scan([]byte(value.(string))))
	}
}

// M0-04：超出存储精度必须报错，不让数据库隐式舍入 / Reject storage precision loss before SQL.
func TestM004AmountRejectsLossyInput(t *testing.T) {
	for _, input := range []string{"0.0000001", "100000000000000", "-100000000000000", "1e3", "NaN", " 1", "1 ", "+1", "1.", ".1", ""} {
		_, err := Parse(input)
		require.Error(t, err, input)
	}
	var result Amount
	for _, input := range []string{"1.1", "null", "{}"} {
		require.Error(t, json.Unmarshal([]byte(input), &result))
	}
	for _, input := range []any{1.1, nil, int64(1)} {
		require.Error(t, result.Scan(input))
	}
}
