package biz

import (
	"strings"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/money"
	"cdn-go/pkg/tronaddress"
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
	if w == nil || strings.TrimSpace(w.Name) == "" || len(w.Name) > 200 || w.Currency != "USDT" || w.Network != "TRC20" || !tronaddress.Valid(w.Address) {
		return AdminError("INVALID_REQUEST")
	}
	return nil
}
