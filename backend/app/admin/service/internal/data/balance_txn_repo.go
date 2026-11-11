package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/order"
	appviewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/money"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type balanceEntry struct {
	userID   uint64
	operator uint32
	orderID  *uint64
	kind     balancetxn.Type
	amount   money.Amount
	remark   string
	key      string
	now      time.Time
}

// appendBalanceTxn requires the caller to hold the account lock until commit.
func appendBalanceTxn(ctx context.Context, tx *ent.Tx, entry balanceEntry) (*ent.BalanceTxn, error) {
	return tx.BalanceTxn.Create().SetUserID(entry.userID).SetOperatorID(uint64(entry.operator)).
		SetNillableOrderID(entry.orderID).SetType(entry.kind).SetAmount(entry.amount).
		SetRemark(entry.remark).SetIdempotencyKey(entry.key).SetCreatedAt(entry.now).SetUpdatedAt(entry.now).Save(ctx)
}

func balanceTxnDTO(row *ent.BalanceTxn) *pb.BalanceTxn {
	return &pb.BalanceTxn{
		Id: row.ID, Type: pb.BalanceTxnType(pb.BalanceTxnType_value["BALANCE_TXN_TYPE_"+string(row.Type)]),
		Amount: row.Amount.String(), OrderId: row.OrderID, CreatedAt: timestamppb.New(row.CreatedAt),
	}
}

func adminBalanceTxnDTO(row *ent.BalanceTxn) *pb.AdminBalanceTxn {
	return &pb.AdminBalanceTxn{Transaction: balanceTxnDTO(row), UserId: row.UserID, OperatorId: row.OperatorID, Remark: row.Remark}
}

// financeBalance uses exact SQL SUM over the ledger (R-FIN-01). Totals can exceed the width of one ledger entry.
func financeBalance(ctx context.Context, c *ent.Client, id uint64) (decimal.Decimal, error) {
	var values []string
	err := c.BalanceTxn.Query().Where(balancetxn.UserIDEQ(id)).Aggregate(func(s *sql.Selector) string {
		return "COALESCE(" + sql.Sum(s.C(balancetxn.FieldAmount)) + ", 0)::text"
	}).Scan(ctx, &values)
	if err != nil {
		return decimal.Zero, err
	}
	if len(values) != 1 {
		return decimal.Zero, fmt.Errorf("balance aggregate returned %d rows", len(values))
	}
	return decimal.NewFromString(values[0])
}

func (r *FinanceRepo) GetBalance(ctx context.Context, id uint64) (*pb.Balance, error) {
	ctx = appviewer.NewSystemViewerContext(ctx)
	if err := financeCustomerExists(ctx, r.client, id); err != nil {
		return nil, err
	}
	amount, err := financeBalance(ctx, r.client, id)
	if err != nil {
		return nil, err
	}
	return &pb.Balance{Amount: amount.String(), Currency: biz.FinanceCurrency}, nil
}

func requireSufficientBalance(ctx context.Context, tx *ent.Tx, id uint64, debit decimal.Decimal) error {
	balance, err := financeBalance(ctx, tx.Client(), id)
	if err != nil {
		return err
	}
	if balance.LessThan(debit) {
		return pb.ErrorFinanceErrorReasonInsufficientBalance("余额不足，请先充值")
	}
	return nil
}

func (r *FinanceRepo) AdjustBalance(ctx context.Context, actor uint32, req *pb.AdjustBalanceRequest) (*pb.AdminBalanceTxn, error) {
	amount, err := biz.FinanceAmount(req.GetAmount(), true)
	if err != nil {
		return nil, err
	}
	reason, err := biz.FinanceReason(req.GetReason())
	if err != nil {
		return nil, err
	}
	normalized := &pb.AdjustBalanceRequest{UserId: req.GetUserId(), Amount: amount.String(), Reason: reason}
	return financeMutation(ctx, r, actor, appjwt.UserTypeAdmin, balanceAdjust, normalized, &pb.AdminBalanceTxn{},
		func(ctx context.Context, tx *ent.Tx) error {
			return financeCustomerExists(ctx, tx.Client(), normalized.UserId)
		}, func(ctx context.Context, tx *ent.Tx) (*pb.AdminBalanceTxn, error) {
			if err := lockFinanceAccount(ctx, tx, normalized.UserId); err != nil {
				return nil, err
			}
			kind := balancetxn.TypeADMIN_CREDIT
			if amount.Decimal().IsNegative() {
				if err := requireSufficientBalance(ctx, tx, normalized.UserId, amount.Decimal().Abs()); err != nil {
					return nil, err
				}
				kind = balancetxn.TypeADMIN_DEBIT
			}
			now := r.stamp()
			row, err := appendBalanceTxn(ctx, tx, balanceEntry{userID: normalized.UserId, operator: actor, kind: kind, amount: amount,
				remark: reason, key: "adjustment:" + uuid.NewString(), now: now})
			if err != nil {
				return nil, err
			}
			event := financeAudit{Event: string(kind), UserID: row.UserID, LedgerID: row.ID, Amount: row.Amount.String()}
			if err = persistFinanceAudit(ctx, tx, actor, "cdn_balance_txn", row.ID, operationauditlog.ActionCreate, now, event); err != nil {
				return nil, err
			}
			return adminBalanceTxnDTO(row), nil
		})
}

// FinanceSettlement is the priced snapshot supplied by an authorized purchase or assignment caller.
type FinanceSettlement struct {
	UserID     uint32
	OperatorID uint32
	Kind       order.Type
	Original   money.Amount
	Discount   money.Amount
	Payable    money.Amount
	Snapshot   json.RawMessage
	Remark     string
}

// CompleteOrderTx writes the order, ledger and audit in the caller's fulfillment transaction (R-FIN-04/05/08).
// The caller owns a PostgreSQL READ COMMITTED transaction, has acquired the license fence,
// and applies idempotency to the whole fulfillment.
func (r *FinanceRepo) CompleteOrderTx(ctx context.Context, tx *ent.Tx, input FinanceSettlement) (*ent.Order, error) {
	switch input.Kind {
	case order.TypePACKAGE_NEW, order.TypePACKAGE_RENEW, order.TypePACKAGE_CHANGE, order.TypeUPGRADE_PACK, order.TypeTRAFFIC_PACK:
	case order.TypeADMIN_ASSIGN:
		if !input.Original.Decimal().IsZero() {
			return nil, pb.ErrorFinanceErrorReasonInvalidAmount("管理员分配订单的金额必须为零")
		}
	default:
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("订单类型不支持即时结算")
	}
	original, discount, payable := input.Original.Decimal(), input.Discount.Decimal(), input.Payable.Decimal()
	if original.IsNegative() || discount.IsNegative() || payable.IsNegative() || !original.Sub(discount).Equal(payable) {
		return nil, pb.ErrorFinanceErrorReasonInvalidAmount("订单金额无效")
	}
	if tx == nil || input.OperatorID == 0 || !json.Valid(input.Snapshot) {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("订单快照或操作者无效")
	}
	if err := checkSettlementIsolation(ctx, tx); err != nil {
		return nil, err
	}
	if err := lockFinanceAccount(ctx, tx, uint64(input.UserID)); err != nil {
		return nil, err
	}
	method := order.PaymentMethodBALANCE
	if input.Kind == order.TypeADMIN_ASSIGN {
		method = order.PaymentMethodNONE
	}
	if payable.IsPositive() {
		if err := requireSufficientBalance(ctx, tx, uint64(input.UserID), payable); err != nil {
			return nil, err
		}
	}
	now := r.stamp()
	row, err := tx.Order.Create().SetOrderNo(uuid.NewString()).SetUserID(uint64(input.UserID)).
		SetType(input.Kind).SetStatus(order.StatusPAID).SetPaymentMethod(method).
		SetOriginalAmount(input.Original).SetDiscountAmount(input.Discount).SetPayableAmount(input.Payable).
		SetSnapshotJSON(input.Snapshot).SetRemark(input.Remark).SetPaidAt(now).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return nil, err
	}
	event := financeAudit{Event: "ORDER_SETTLE", UserID: row.UserID, OrderID: row.ID, Status: string(row.Status), Amount: input.Payable.String()}
	if payable.IsPositive() {
		debit, err := money.FromDecimal(payable.Neg())
		if err != nil {
			return nil, err
		}
		ledger, err := appendBalanceTxn(ctx, tx, balanceEntry{userID: row.UserID, operator: input.OperatorID, orderID: &row.ID,
			kind: balancetxn.TypePURCHASE, amount: debit, key: fmt.Sprintf("purchase:%d", row.ID), now: now})
		if err != nil {
			return nil, err
		}
		event.LedgerID = ledger.ID
	}
	if err = persistFinanceAudit(ctx, tx, input.OperatorID, "cdn_order", row.ID, operationauditlog.ActionCreate, now, event); err != nil {
		return nil, err
	}
	return row, nil
}

// A higher isolation level can keep a snapshot from before the account lock was acquired.
func checkSettlementIsolation(ctx context.Context, tx *ent.Tx) (err error) {
	rows, err := tx.QueryContext(ctx, "SHOW transaction_isolation")
	if err != nil {
		return fmt.Errorf("read settlement isolation: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return errors.Join(fmt.Errorf("missing settlement isolation"), rows.Err())
	}
	var isolation string
	if err = rows.Scan(&isolation); err != nil {
		return err
	}
	if isolation != "read committed" {
		return fmt.Errorf("finance settlement requires READ COMMITTED isolation, got %s", isolation)
	}
	return rows.Err()
}
