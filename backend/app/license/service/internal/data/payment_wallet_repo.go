package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/paymentwallet"
	"context"
)

func walletDTO(w *ent.PaymentWallet) *pb.PaymentWallet {
	return &pb.PaymentWallet{Id: w.ID, Revision: w.Revision, Name: w.Name, Currency: string(w.Currency), Network: string(w.Network), Address: w.Address, Enabled: w.Enabled}
}
func (r *StoreRepo) SavePaymentWallet(ctx context.Context, actor uint64, create *pb.CreatePaymentWalletRequest, update *pb.UpdatePaymentWalletRequest) (result *pb.PaymentWallet, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		var row *ent.PaymentWallet
		if create != nil {
			d := create.Data
			if d == nil || d.Id != 0 || d.Revision != 0 {
				return biz.AdminError("INVALID_REQUEST")
			}
			if err := biz.ValidatePaymentWallet(d); err != nil {
				return err
			}
			var e error
			row, e = tx.PaymentWallet.Create().SetName(d.Name).SetAddress(d.Address).SetEnabled(d.Enabled).Save(ctx)
			if e != nil {
				return e
			}
		} else {
			if update == nil || update.Id == 0 || update.Revision == 0 || update.Data == nil || update.UpdateMask == nil {
				return biz.AdminError("INVALID_REQUEST")
			}
			fields, e := biz.UpdateFields(update.UpdateMask.Paths, "name", "address", "enabled")
			if e != nil {
				return e
			}
			old, e := tx.PaymentWallet.Query().Where(paymentwallet.IDEQ(update.Id)).ForUpdate().Only(ctx)
			if e != nil {
				return readError(e)
			}
			if old.Revision != update.Revision {
				return biz.AdminError("CONFLICT_REVISION")
			}
			d := walletDTO(old)
			if fields["name"] {
				d.Name = update.Data.Name
			}
			if fields["address"] {
				d.Address = update.Data.Address
			}
			if fields["enabled"] {
				d.Enabled = update.Data.Enabled
			}
			if e = biz.ValidatePaymentWallet(d); e != nil {
				return e
			}
			row, e = tx.PaymentWallet.UpdateOneID(old.ID).SetName(d.Name).SetAddress(d.Address).SetEnabled(d.Enabled).AddRevision(1).Save(ctx)
			if e != nil {
				return e
			}
		}
		result = walletDTO(row)
		return audit(ctx, tx, actor, "store:wallet", "", 0, 0, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
