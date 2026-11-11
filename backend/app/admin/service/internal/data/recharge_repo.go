package data

import (
	"context"
	"errors"
	"fmt"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/paymentwallet"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/money"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func orderDTO(row *ent.Order) (*pb.Order, error) {
	out := &pb.Order{
		Id: row.ID, OrderNo: row.OrderNo, Type: pb.OrderType(pb.OrderType_value["ORDER_TYPE_"+string(row.Type)]),
		Status:         pb.OrderStatus(pb.OrderStatus_value["ORDER_STATUS_"+string(row.Status)]),
		PaymentMethod:  pb.OrderPaymentMethod(pb.OrderPaymentMethod_value["ORDER_PAYMENT_METHOD_"+string(row.PaymentMethod)]),
		Currency:       string(row.Currency),
		OriginalAmount: row.OriginalAmount.String(), DiscountAmount: row.DiscountAmount.String(), PayableAmount: row.PayableAmount.String(),
		TxHash: row.TxHash, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
	if len(row.WalletSnapshotJSON) > 0 {
		out.Wallet = &pb.PaymentDestination{}
		if err := protojson.Unmarshal(row.WalletSnapshotJSON, out.Wallet); err != nil {
			return nil, fmt.Errorf("decode wallet snapshot for order %d: %w", row.ID, err)
		}
	}
	if row.ReceivedAmount != nil {
		amount := row.ReceivedAmount.String()
		out.ReceivedAmount = &amount
	}
	if row.Status == order.StatusREJECTED {
		out.RejectionReason = &row.ReviewNote
	}
	if row.ReviewedAt != nil {
		out.ReviewedAt = timestamppb.New(*row.ReviewedAt)
	}
	if row.PaidAt != nil {
		out.PaidAt = timestamppb.New(*row.PaidAt)
	}
	return out, nil
}

func adminOrderDTO(row *ent.Order) (*pb.AdminOrder, error) {
	dto, err := orderDTO(row)
	if err != nil {
		return nil, err
	}
	return &pb.AdminOrder{
		Order: dto, UserId: row.UserID, ReviewedBy: row.ReviewedBy, ReviewNote: row.ReviewNote,
		Remark: row.Remark, SnapshotJson: string(row.SnapshotJSON),
	}, nil
}

func financeOrder(ctx context.Context, c *ent.Client, id uint64, owner uint32, lock bool) (*ent.Order, error) {
	if !biz.ValidNodeID(id) {
		return nil, pb.ErrorFinanceErrorReasonNotFound("订单不存在")
	}
	query := c.Order.Query().Where(order.IDEQ(id))
	if owner != 0 {
		query.Where(order.UserIDEQ(uint64(owner)))
	}
	if lock {
		query.ForUpdate()
	}
	row, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, pb.ErrorFinanceErrorReasonNotFound("订单不存在")
	}
	return row, err
}

func (r *FinanceRepo) GetOrder(ctx context.Context, id uint64) (*pb.AdminOrder, error) {
	row, err := financeOrder(ctx, r.client, id, 0, false)
	if err != nil {
		return nil, err
	}
	return adminOrderDTO(row)
}

func (r *FinanceRepo) GetOwnOrder(ctx context.Context, actor uint32, id uint64) (*pb.Order, error) {
	if actor == 0 {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	row, err := financeOrder(ctx, r.client, id, actor, false)
	if err != nil {
		return nil, err
	}
	return orderDTO(row)
}

func (r *FinanceRepo) CreateRecharge(ctx context.Context, actor uint32, req *pb.CreateRechargeRequest) (*pb.Order, error) {
	if !biz.ValidNodeID(req.GetWalletId()) {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("请选择启用的收款钱包")
	}
	amount, err := biz.FinanceAmount(req.GetAmount(), false)
	if err != nil {
		return nil, err
	}
	normalized := &pb.CreateRechargeRequest{WalletId: req.GetWalletId(), Amount: amount.String()}
	return financeMutation(ctx, r, actor, appjwt.UserTypeCustomer, rechargeCreate, normalized, &pb.Order{}, nil,
		func(ctx context.Context, tx *ent.Tx) (*pb.Order, error) {
			// A wallet edit/disable cannot cross the order's selected address snapshot (R-FIN-02, U-070).
			wallet, err := tx.PaymentWallet.Query().Where(paymentwallet.IDEQ(normalized.WalletId), paymentwallet.EnabledEQ(true)).ForShare().Only(ctx)
			if ent.IsNotFound(err) {
				return nil, pb.ErrorFinanceErrorReasonWalletUnavailable("所选收款钱包已停用或不存在")
			}
			if err != nil {
				return nil, err
			}
			snapshot, err := protojson.Marshal(paymentDestination(wallet))
			if err != nil {
				return nil, err
			}
			now := r.stamp()
			row, err := tx.Order.Create().SetOrderNo(uuid.NewString()).SetUserID(uint64(actor)).
				SetType(order.TypeRECHARGE).SetStatus(order.StatusAWAITING_TRANSFER).
				SetPaymentMethod(order.PaymentMethodUSDT_TRANSFER).SetNetwork(order.NetworkTRC20).SetWalletSnapshotJSON(snapshot).
				SetOriginalAmount(amount).SetPayableAmount(amount).SetDiscountAmount(money.Amount{}).
				SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			if err != nil {
				return nil, err
			}
			event := financeAudit{Event: "RECHARGE_CREATE", UserID: row.UserID, OrderID: row.ID, Status: string(row.Status), Amount: amount.String()}
			if err = persistFinanceAudit(ctx, tx, actor, "cdn_order", row.ID, operationauditlog.ActionCreate, now, event); err != nil {
				return nil, err
			}
			return orderDTO(row)
		})
}

func authorizeFinanceOrder(id uint64, owner uint32) func(context.Context, *ent.Tx) error {
	return func(ctx context.Context, tx *ent.Tx) error {
		_, err := financeOrder(ctx, tx.Client(), id, owner, false)
		return err
	}
}

func requireRechargeState(row *ent.Order, status order.Status) error {
	if row.Type != order.TypeRECHARGE || row.Status != status {
		return pb.ErrorFinanceErrorReasonInvalidOrderState("当前订单状态不支持此操作")
	}
	return nil
}

func (r *FinanceRepo) SubmitRechargeProof(ctx context.Context, actor uint32, req *pb.SubmitRechargeProofRequest) (*pb.Order, error) {
	hash, err := biz.FinanceHash(req.GetTxHash())
	if err != nil {
		return nil, err
	}
	normalized := &pb.SubmitRechargeProofRequest{Id: req.GetId(), TxHash: hash}
	return r.customerRechargeTransition(ctx, actor, normalized.Id, rechargeProof, normalized, order.StatusPENDING_REVIEW, &hash, "RECHARGE_PROOF")
}

func (r *FinanceRepo) CancelRecharge(ctx context.Context, actor uint32, req *pb.CancelRechargeRequest) (*pb.Order, error) {
	normalized := &pb.CancelRechargeRequest{Id: req.GetId()}
	return r.customerRechargeTransition(ctx, actor, normalized.Id, rechargeCancel, normalized, order.StatusCANCELLED, nil, "RECHARGE_CANCEL")
}

func (r *FinanceRepo) customerRechargeTransition(ctx context.Context, actor uint32, id uint64, action string, req proto.Message, next order.Status, hash *string, eventName string) (*pb.Order, error) {
	return financeMutation(ctx, r, actor, appjwt.UserTypeCustomer, action, req, &pb.Order{}, authorizeFinanceOrder(id, actor),
		func(ctx context.Context, tx *ent.Tx) (*pb.Order, error) {
			row, err := financeOrder(ctx, tx.Client(), id, actor, true)
			if err != nil {
				return nil, err
			}
			if err = requireRechargeState(row, order.StatusAWAITING_TRANSFER); err != nil {
				return nil, err
			}
			now := r.stamp()
			updated, err := tx.Order.UpdateOne(row).SetStatus(next).SetNillableTxHash(hash).SetUpdatedAt(now).Save(ctx)
			if err != nil {
				return nil, err
			}
			event := financeAudit{Event: eventName, UserID: row.UserID, OrderID: id, FromStatus: string(row.Status), Status: string(updated.Status)}
			if err = persistFinanceAudit(ctx, tx, actor, "cdn_order", id, operationauditlog.ActionUpdate, now, event); err != nil {
				return nil, err
			}
			return orderDTO(updated)
		})
}

func (r *FinanceRepo) RejectRecharge(ctx context.Context, actor uint32, req *pb.RejectRechargeRequest) (*pb.AdminOrder, error) {
	reason, err := biz.FinanceReason(req.GetReason())
	if err != nil {
		return nil, err
	}
	normalized := &pb.RejectRechargeRequest{Id: req.GetId(), Reason: reason}
	return financeMutation(ctx, r, actor, appjwt.UserTypeAdmin, rechargeReject, normalized, &pb.AdminOrder{}, authorizeFinanceOrder(normalized.Id, 0),
		func(ctx context.Context, tx *ent.Tx) (*pb.AdminOrder, error) {
			row, err := financeOrder(ctx, tx.Client(), normalized.Id, 0, true)
			if err != nil {
				return nil, err
			}
			if err = requireRechargeState(row, order.StatusPENDING_REVIEW); err != nil {
				return nil, err
			}
			now := r.stamp()
			updated, err := tx.Order.UpdateOne(row).SetStatus(order.StatusREJECTED).
				SetReviewedBy(uint64(actor)).SetReviewedAt(now).SetReviewNote(reason).SetUpdatedAt(now).Save(ctx)
			if err != nil {
				return nil, err
			}
			event := financeAudit{Event: "RECHARGE_REJECT", UserID: row.UserID, OrderID: row.ID, FromStatus: string(row.Status), Status: string(updated.Status)}
			if err = persistFinanceAudit(ctx, tx, actor, "cdn_order", row.ID, operationauditlog.ActionUpdate, now, event); err != nil {
				return nil, err
			}
			return adminOrderDTO(updated)
		})
}

func (r *FinanceRepo) ApproveRecharge(ctx context.Context, actor uint32, req *pb.ApproveRechargeRequest) (*pb.AdminOrder, error) {
	hash, err := biz.FinanceHash(req.GetTxHash())
	if err != nil {
		return nil, err
	}
	amount, err := biz.FinanceAmount(req.GetReceivedAmount(), false)
	if err != nil {
		return nil, err
	}
	note, err := biz.FinanceNote(req.GetNote())
	if err != nil {
		return nil, err
	}
	normalized := &pb.ApproveRechargeRequest{Id: req.GetId(), TxHash: hash, ReceivedAmount: amount.String(), Note: note}
	var target uint64
	return financeMutation(ctx, r, actor, appjwt.UserTypeAdmin, rechargeApprove, normalized, &pb.AdminOrder{},
		func(ctx context.Context, tx *ent.Tx) error {
			row, err := financeOrder(ctx, tx.Client(), normalized.Id, 0, false)
			if err == nil {
				target = row.UserID
			}
			return err
		}, func(ctx context.Context, tx *ent.Tx) (*pb.AdminOrder, error) {
			if err := lockFinanceAccount(ctx, tx, target); err != nil {
				return nil, err
			}
			row, err := financeOrder(ctx, tx.Client(), normalized.Id, 0, true)
			if err != nil {
				return nil, err
			}
			if err = requireRechargeState(row, order.StatusPENDING_REVIEW); err != nil {
				return nil, err
			}
			if row.TxHash == nil {
				return nil, fmt.Errorf("pending recharge order %d is missing a transaction hash", row.ID)
			}
			if err = biz.CheckRechargeApproval(*row.TxHash, hash, row.PayableAmount, amount); err != nil {
				return nil, err
			}
			now := r.stamp()
			updated, err := tx.Order.UpdateOne(row).SetStatus(order.StatusAPPROVED).
				SetReceivedAmount(amount).SetPaidAt(now).SetReviewedBy(uint64(actor)).
				SetReviewedAt(now).SetReviewNote(note).SetUpdatedAt(now).Save(ctx)
			if isApprovedTransferConflict(err) {
				return nil, pb.ErrorFinanceErrorReasonHashAlreadyApproved("该网络的交易哈希已用于另一笔充值").WithCause(err)
			}
			if err != nil {
				return nil, err
			}
			key := fmt.Sprintf("recharge:%d", row.ID)
			ledger, err := appendBalanceTxn(ctx, tx, balanceEntry{
				userID: row.UserID, operator: actor, orderID: &row.ID, kind: balancetxn.TypeRECHARGE, amount: amount, key: key, now: now,
			})
			if err != nil {
				return nil, err
			}
			event := financeAudit{Event: "RECHARGE_APPROVE", UserID: row.UserID, OrderID: row.ID, LedgerID: ledger.ID,
				FromStatus: string(row.Status), Status: string(updated.Status), Amount: amount.String()}
			if err = persistFinanceAudit(ctx, tx, actor, "cdn_order", row.ID, operationauditlog.ActionUpdate, now, event); err != nil {
				return nil, err
			}
			return adminOrderDTO(updated)
		})
}

func isApprovedTransferConflict(err error) bool {
	const constraint = "cdn_order_approved_transfer"
	var pgxError *pgconn.PgError
	if errors.As(err, &pgxError) {
		return pgxError.Code == "23505" && pgxError.ConstraintName == constraint
	}
	var pqError *pq.Error
	return errors.As(err, &pqError) && pqError.Code == "23505" && pqError.Constraint == constraint
}
