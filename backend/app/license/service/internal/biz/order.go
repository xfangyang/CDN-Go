package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/idempotency"
	"cdn-go/pkg/money"
	"context"
	"encoding/hex"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"math"
	"slices"
	"strings"
	"time"
)

// StoreIdentity is resolved from the verified account, never from request fields.
// 身份归属来自已验证账号，客户端没有选择客户的入口。
type StoreIdentity struct{ AccountID, CustomerID uint64 }
type OrderTx interface {
	Authorize(context.Context, StoreIdentity) error
	Idempotency() idempotency.Repository
	Create(context.Context, StoreIdentity, *pb.CreateOrderRequest, time.Time, time.Duration) (*pb.Order, error)
	Order(context.Context, uint64, uint64) (*pb.Order, error)
	Save(context.Context, *pb.Order) error
	License(context.Context, uint64, uint64) (*pb.License, error)
	SaveRenewal(context.Context, *pb.License) error
	Grant(context.Context, *pb.Order) (uint64, error)
	Audit(context.Context, uint64, string, *pb.Order) error
}
type OrderRepository interface {
	WithOrderTransaction(context.Context, func(OrderTx) error) error
}
type Orders struct {
	repo    OrderRepository
	idem    *idempotency.Executor
	now     func() time.Time
	timeout time.Duration
}

func NewOrders(r OrderRepository, now func() time.Time, timeout time.Duration) (*Orders, error) {
	e, err := idempotency.New("license", "order:create", "order:proof", "order:cancel", "order:review")
	if err != nil || r == nil || now == nil || timeout <= 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	return &Orders{r, e, now, timeout}, nil
}
func (s *Orders) execute(ctx context.Context, identity uint64, key, action string, request proto.Message, authorize func(OrderTx) error, work func(OrderTx) (*pb.Order, error)) (*pb.Order, error) {
	if identity == 0 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	normalized, err := idempotency.NormalizeProto(request)
	if err != nil {
		return nil, err
	}
	var result pb.Order
	err = s.repo.WithOrderTransaction(ctx, func(tx OrderTx) error {
		out, err := s.idem.Execute(ctx, tx.Idempotency(), idempotency.Request{Identity: idempotency.Identity{Kind: "account", ID: identity}, Key: key, Action: action, Normalized: normalized}, func(context.Context) error { return authorize(tx) }, func(context.Context) ([]byte, error) {
			o, err := work(tx)
			if err != nil {
				return nil, err
			}
			return proto.Marshal(o)
		})
		if err != nil {
			return err
		}
		return proto.Unmarshal(out.Result, &result)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
func (s *Orders) Create(ctx context.Context, who StoreIdentity, key string, r *pb.CreateOrderRequest) (*pb.Order, error) {
	if r == nil || r.StorePackageId == 0 || r.PaymentWalletId == 0 || who.CustomerID == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	return s.execute(ctx, who.AccountID, key, "order:create", r, func(tx OrderTx) error { return tx.Authorize(ctx, who) }, func(tx OrderTx) (*pb.Order, error) { return tx.Create(ctx, who, r, s.now().UTC(), s.timeout) })
}
func NormalizeTransactionHash(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) != 64 {
		return "", AdminError("INVALID_REQUEST")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", AdminError("INVALID_REQUEST")
	}
	return value, nil
}
func (s *Orders) Proof(ctx context.Context, who StoreIdentity, key string, request *pb.SubmitOrderProofRequest) (*pb.Order, error) {
	if request == nil || request.Id == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	r := proto.Clone(request).(*pb.SubmitOrderProofRequest)
	var err error
	r.TransactionHash, err = NormalizeTransactionHash(r.TransactionHash)
	if err != nil {
		return nil, err
	}
	var row *pb.Order
	return s.execute(ctx, who.AccountID, key, "order:proof", r, func(tx OrderTx) error {
		if e := tx.Authorize(ctx, who); e != nil {
			return e
		}
		var e error
		row, e = tx.Order(ctx, r.Id, who.CustomerID)
		return e
	}, func(tx OrderTx) (*pb.Order, error) {
		if row.Status != "AWAITING_TRANSFER" {
			return nil, AdminError("RESOURCE_CONFLICT")
		}
		if !s.now().Before(row.ExpiresAt.AsTime()) {
			return nil, AdminError("RESOURCE_CONFLICT")
		}
		row.Status = "PENDING_REVIEW"
		row.TransactionHash = r.TransactionHash
		return row, tx.Save(ctx, row)
	})
}
func (s *Orders) Cancel(ctx context.Context, who StoreIdentity, key string, r *pb.GetOrderRequest) (*pb.Order, error) {
	if r == nil || r.Id == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	var row *pb.Order
	return s.execute(ctx, who.AccountID, key, "order:cancel", r, func(tx OrderTx) error {
		if e := tx.Authorize(ctx, who); e != nil {
			return e
		}
		var e error
		row, e = tx.Order(ctx, r.Id, who.CustomerID)
		return e
	}, func(tx OrderTx) (*pb.Order, error) {
		if row.Status != "AWAITING_TRANSFER" {
			return nil, AdminError("RESOURCE_CONFLICT")
		}
		row.Status = "CANCELLED"
		row.Reason = "customer cancelled"
		return row, tx.Save(ctx, row)
	})
}

// R-LIC-09/U-013: renewal changes duration only, preserving administrative state and all entitlements.
// 续费不改变管理状态、额度、功能、宽限或离线租约。
func ApplyRenewal(l *pb.License, days uint32, now time.Time) error {
	if l == nil || (l.Status != pb.LicenseStatus_LICENSE_STATUS_ACTIVE && l.Status != pb.LicenseStatus_LICENSE_STATUS_SUSPENDED) || days == 0 || days > math.MaxInt32 {
		return AdminError("LICENSE_STATE_INVALID")
	}
	if l.ExpiresAt == nil {
		if int64(l.DurationDays)+int64(days) > math.MaxInt32 {
			return AdminError("INVALID_REQUEST")
		}
		l.DurationDays += int32(days)
	} else {
		base := l.ExpiresAt.AsTime()
		if now.After(base) {
			base = now
		}
		end := base.AddDate(0, 0, int(days))
		if end.Year() > 9999 {
			return AdminError("INVALID_REQUEST")
		}
		l.ExpiresAt = timestamppb.New(end)
	}
	l.Revision++
	return nil
}
func MatchingEntitlements(l *pb.License, nodes int32, features []string) bool {
	a := slices.Clone(l.Features)
	b := slices.Clone(features)
	slices.Sort(a)
	slices.Sort(b)
	return l.NodeLimit == nodes && slices.Equal(a, b)
}
func ReviewAmount(r *pb.ReviewOrderRequest, row *pb.Order) (money.Amount, error) {
	if r == nil || row == nil || row.Status != "PENDING_REVIEW" || len(r.Reason) > 1000 {
		return money.Amount{}, AdminError("RESOURCE_CONFLICT")
	}
	if !r.Approve {
		if strings.TrimSpace(r.Reason) == "" {
			return money.Amount{}, AdminError("INVALID_REQUEST")
		}
		return money.Amount{}, nil
	}
	h, err := NormalizeTransactionHash(r.TransactionHash)
	if err != nil || h != row.TransactionHash {
		return money.Amount{}, AdminError("INVALID_REQUEST")
	}
	received, err := money.Parse(r.AmountReceived)
	if err != nil {
		return money.Amount{}, AdminError("INVALID_REQUEST")
	}
	due, err := StoreAmount(row.AmountDue)
	if err != nil {
		return money.Amount{}, err
	}
	if received.Decimal().LessThan(due.Decimal()) {
		return money.Amount{}, AdminError("INVALID_REQUEST")
	}
	return received, nil
}
