package biz

import (
	"encoding/hex"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"
	"cdn-go/pkg/tronaddress"
)

const FinanceCurrency = "USDT"

// FinanceAmount accepts the precision approved in U-070 without rounding or float conversion.
func FinanceAmount(value string, signed bool) (money.Amount, error) {
	if dot := strings.IndexByte(value, '.'); dot >= 0 && len(value)-dot-1 > 6 {
		return money.Amount{}, pb.ErrorFinanceErrorReasonInvalidAmount("金额最多支持六位小数")
	}
	amount, err := money.Parse(value)
	if err != nil || amount.Decimal().IsZero() || (!signed && amount.Decimal().IsNegative()) {
		return money.Amount{}, pb.ErrorFinanceErrorReasonInvalidAmount("请输入有效的 USDT 金额").WithCause(err)
	}
	return amount, nil
}

// FinanceWalletFields validates the public destination for R-FIN-02 and R-FIN-06.
func FinanceWalletFields(rawName, rawAddress string) (name, address string, err error) {
	name, address = strings.TrimSpace(rawName), strings.TrimSpace(rawAddress)
	if name == "" || len(name) > 200 || strings.ContainsRune(name, 0) || !tronaddress.Valid(address) {
		return "", "", pb.ErrorFinanceErrorReasonInvalidWallet("请填写钱包名称和有效的 TRON 收款地址")
	}
	return name, address, nil
}

// FinanceHash accepts the hexadecimal value independently of its case. / 交易哈希统一为小写。
func FinanceHash(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) == 64 {
		if _, err := hex.DecodeString(value); err == nil {
			return value, nil
		}
	}
	return "", pb.ErrorFinanceErrorReasonInvalidHash("交易哈希必须是 64 位十六进制字符")
}

func FinanceReason(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 512 || strings.ContainsRune(value, 0) {
		return "", pb.ErrorFinanceErrorReasonReasonRequired("请填写原因，最多 512 字节")
	}
	return value, nil
}

func FinanceNote(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	return FinanceReason(value)
}

// CheckRechargeApproval checks R-FIN-03 before the order and ledger are changed.
func CheckRechargeApproval(submitted, confirmed string, due, received money.Amount) error {
	if submitted != confirmed {
		return pb.ErrorFinanceErrorReasonHashMismatch("交易哈希与用户提交的值不一致")
	}
	if received.Decimal().LessThan(due.Decimal()) {
		return pb.ErrorFinanceErrorReasonUnderpaid("实收金额不得小于应付金额")
	}
	return nil
}
