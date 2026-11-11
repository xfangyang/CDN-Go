package data

import (
	"context"
	"math"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/paymentwallet"
	appjwt "cdn-go/pkg/jwt"

	"google.golang.org/protobuf/types/known/timestamppb"
)

func paymentDestination(row *ent.PaymentWallet) *pb.PaymentDestination {
	return &pb.PaymentDestination{Id: row.ID, Name: row.Name, Currency: string(row.Currency), Network: string(row.Network), Address: row.Address}
}

func paymentWalletDTO(row *ent.PaymentWallet) *pb.PaymentWallet {
	return &pb.PaymentWallet{
		Id: row.ID, Name: row.Name, Currency: string(row.Currency), Network: string(row.Network), Address: row.Address,
		Enabled: row.Enabled, Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func (r *FinanceRepo) GetWallet(ctx context.Context, id uint64) (*pb.PaymentWallet, error) {
	if !biz.ValidNodeID(id) {
		return nil, pb.ErrorFinanceErrorReasonNotFound("钱包不存在")
	}
	row, err := r.client.PaymentWallet.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, pb.ErrorFinanceErrorReasonNotFound("钱包不存在")
	}
	if err != nil {
		return nil, err
	}
	return paymentWalletDTO(row), nil
}

func (r *FinanceRepo) CreateWallet(ctx context.Context, actor uint32, req *pb.CreatePaymentWalletRequest) (*pb.PaymentWallet, error) {
	in := req.GetData()
	name, address, err := biz.FinanceWalletFields(in.GetName(), in.GetAddress())
	if err != nil {
		return nil, err
	}
	return financeTransaction(ctx, r.client, func(ctx context.Context, tx *ent.Tx) (*pb.PaymentWallet, error) {
		if err := financeActor(ctx, tx.Client(), actor, appjwt.UserTypeAdmin); err != nil {
			return nil, err
		}
		if err := r.checkWrite(ctx, tx); err != nil {
			return nil, err
		}
		now := r.stamp()
		row, err := tx.PaymentWallet.Create().SetName(name).SetAddress(address).
			SetEnabled(in.GetEnabled()).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return nil, err
		}
		event := financeAudit{Event: "WALLET_CREATE", Revision: row.Revision, Enabled: &row.Enabled}
		if err = persistFinanceAudit(ctx, tx, actor, "cdn_payment_wallet", row.ID, operationauditlog.ActionCreate, now, event); err != nil {
			return nil, err
		}
		return paymentWalletDTO(row), nil
	})
}

func (r *FinanceRepo) UpdateWallet(ctx context.Context, actor uint32, req *pb.UpdatePaymentWalletRequest) (*pb.PaymentWallet, error) {
	in := req.GetData()
	if in == nil || !biz.ValidNodeID(req.GetId()) || req.GetRevision() == 0 {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("钱包参数无效")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "name", "address", "enabled")
	if err != nil || (fields["name"] && in.Name == nil) || (fields["address"] && in.Address == nil) || (fields["enabled"] && in.Enabled == nil) {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("请提供有效的钱包更新字段").WithCause(err)
	}
	return financeTransaction(ctx, r.client, func(ctx context.Context, tx *ent.Tx) (*pb.PaymentWallet, error) {
		if err := financeActor(ctx, tx.Client(), actor, appjwt.UserTypeAdmin); err != nil {
			return nil, err
		}
		if err := r.checkWrite(ctx, tx); err != nil {
			return nil, err
		}
		row, err := tx.PaymentWallet.Query().Where(paymentwallet.IDEQ(req.GetId())).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return nil, pb.ErrorFinanceErrorReasonNotFound("钱包不存在")
		}
		if err != nil {
			return nil, err
		}
		if row.Revision != req.GetRevision() || row.Revision >= math.MaxInt64 {
			return nil, pb.ErrorFinanceErrorReasonConflictRevision("钱包已更新，请刷新后重试")
		}
		name, address, enabled := row.Name, row.Address, row.Enabled
		if fields["name"] {
			name = in.GetName()
		}
		if fields["address"] {
			address = in.GetAddress()
		}
		if fields["enabled"] {
			enabled = in.GetEnabled()
		}
		name, address, err = biz.FinanceWalletFields(name, address)
		if err != nil {
			return nil, err
		}
		now := r.stamp()
		next, err := tx.PaymentWallet.UpdateOne(row).SetName(name).SetAddress(address).
			SetEnabled(enabled).AddRevision(1).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return nil, err
		}
		event := financeAudit{Event: "WALLET_UPDATE", Revision: next.Revision, Enabled: &next.Enabled}
		if err = persistFinanceAudit(ctx, tx, actor, "cdn_payment_wallet", row.ID, operationauditlog.ActionUpdate, now, event); err != nil {
			return nil, err
		}
		return paymentWalletDTO(next), nil
	})
}
