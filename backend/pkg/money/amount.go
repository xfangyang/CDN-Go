// Package money 提供精确的 USDT 金额传输和存储类型 / Package money provides exact USDT transport and storage.
package money

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"
)

// SQLType 是新业务金额列的类型 / SQLType is the database type for new monetary columns.
const SQLType = "numeric(20,6)"

var decimalSyntax = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)
var limit = decimal.New(1, 14)

// Amount 始终使用 decimal；零值为零金额 / Amount always uses decimal; its zero value is zero.
type Amount struct{ value decimal.Decimal }

// Parse 拒绝精度或范围溢出，不悄悄舍入 / Parse rejects precision or range loss rather than silently rounding.
func Parse(value string) (Amount, error) {
	if len(value) > 64 || !decimalSyntax.MatchString(value) {
		return Amount{}, fmt.Errorf("invalid decimal amount")
	}
	d, err := decimal.NewFromString(value)
	if err != nil {
		return Amount{}, fmt.Errorf("parse amount: %w", err)
	}
	return FromDecimal(d)
}

// FromDecimal 校验 NUMERIC(20,6) 的无损存储 / FromDecimal checks lossless NUMERIC(20,6) storage.
func FromDecimal(value decimal.Decimal) (Amount, error) {
	if value.Abs().GreaterThanOrEqual(limit) || !value.Equal(value.Truncate(6)) {
		return Amount{}, fmt.Errorf("amount exceeds NUMERIC(20,6)")
	}
	return Amount{value: value}, nil
}

// Decimal 返回不可变的精确值 / Decimal returns the immutable exact value.
func (a Amount) Decimal() decimal.Decimal     { return a.value }
func (a Amount) String() string               { return a.value.String() }
func (a Amount) MarshalJSON() ([]byte, error) { return json.Marshal(a.String()) }
func (a *Amount) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("amount must be a JSON decimal string: %w", err)
	}
	parsed, err := Parse(value)
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}

// Value 使用字符串传给 SQL，禁止 float64 中转 / Value sends a decimal string to SQL without floating point conversion.
func (a Amount) Value() (driver.Value, error) { return a.value.StringFixed(6), nil }
func (a *Amount) Scan(source any) error {
	var value string
	switch v := source.(type) {
	case string:
		value = v
	case []byte:
		value = string(v)
	default:
		return fmt.Errorf("amount requires a non-null SQL decimal string, received %T", source)
	}
	result, err := Parse(value)
	if err != nil {
		return err
	}
	*a = result
	return nil
}
