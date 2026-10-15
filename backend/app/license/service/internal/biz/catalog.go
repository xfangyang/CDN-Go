package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/money"
	"crypto/sha256"
	"math/big"
	"strings"
)

func ValidateStorePackage(p *pb.StorePackage) error {
	if p == nil || strings.TrimSpace(p.Name) == "" || len(p.Name) > 200 || p.TemplateId == 0 || p.Currency != "USDT" || p.DurationDays != 0 || p.NodeLimit != 0 || len(p.Features) != 0 || p.GraceDays != 0 || p.OfflineLeaseHours != 0 {
		return AdminError("INVALID_REQUEST")
	}
	_, err := StoreAmount(p.Price)
	return err
}
func StoreAmount(raw string) (money.Amount, error) {
	if dot := strings.IndexByte(raw, '.'); dot >= 0 && len(raw)-dot-1 > 6 {
		return money.Amount{}, AdminError("INVALID_REQUEST")
	}
	amount, err := money.Parse(raw)
	if err != nil || !amount.Decimal().IsPositive() {
		return money.Amount{}, AdminError("INVALID_REQUEST")
	}
	return amount, nil
}
func ValidatePaymentWallet(w *pb.PaymentWallet) error {
	if w == nil || strings.TrimSpace(w.Name) == "" || len(w.Name) > 200 || w.Currency != "USDT" || w.Network != "TRC20" || !tronAddress(w.Address) {
		return AdminError("INVALID_REQUEST")
	}
	return nil
}

// TRON Base58Check address: version 0x41, 20-byte account and double-SHA256 checksum.
// 只处理公开收款地址，不接受或生成钱包私钥。
func tronAddress(address string) bool {
	if len(address) != 34 || address[0] != 'T' {
		return false
	}
	const alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	n := new(big.Int)
	for _, ch := range address {
		i := strings.IndexRune(alphabet, ch)
		if i < 0 {
			return false
		}
		n.Mul(n, big.NewInt(58))
		n.Add(n, big.NewInt(int64(i)))
	}
	b := n.Bytes()
	if len(b) != 25 || b[0] != 0x41 {
		return false
	}
	h := sha256.Sum256(b[:21])
	h = sha256.Sum256(h[:])
	return string(h[:4]) == string(b[21:])
}
