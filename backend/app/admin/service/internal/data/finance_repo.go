package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appviewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/idempotency"
	appjwt "cdn-go/pkg/jwt"

	"google.golang.org/protobuf/proto"
)

const (
	rechargeCreate  = "finance:recharge:create"
	rechargeProof   = "finance:recharge:proof"
	rechargeCancel  = "finance:recharge:cancel"
	rechargeApprove = "finance:recharge:approve"
	rechargeReject  = "finance:recharge:reject"
	balanceAdjust   = "finance:balance:adjust"
)

type FinanceRepo struct {
	client  *ent.Client
	license *LicenseRuntimeRepo
	receipt *idempotency.Executor
	now     func() time.Time
}

func NewFinanceRepo(client *ent.Client, license *LicenseRuntimeRepo) (*FinanceRepo, error) {
	receipt, err := idempotency.New("master", rechargeCreate, rechargeProof, rechargeCancel, rechargeApprove, rechargeReject, balanceAdjust,
		packageCheckout, packageAssign, packageExtend, packageChangeAction, receivableCreate, receivableSettle)
	if err != nil {
		return nil, err
	}
	return &FinanceRepo{client: client, license: license, receipt: receipt, now: time.Now}, nil
}

func (r *FinanceRepo) stamp() time.Time {
	return r.now().UTC().Truncate(time.Microsecond)
}

func (r *FinanceRepo) checkWrite(ctx context.Context, tx *ent.Tx) error {
	if r.license == nil {
		return nil
	}
	return r.license.CheckWriteClient(ctx, tx.Client())
}

func financeTransaction[T any](ctx context.Context, client *ent.Client, run func(context.Context, *ent.Tx) (T, error)) (result T, err error) {
	ctx = appviewer.NewSystemViewerContext(ctx)
	tx, err := client.Tx(ctx)
	if err != nil {
		return result, err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	// Refresh the ledger snapshot after acquiring the account lock, even when
	// the database's default isolation has been changed.
	if _, err = tx.ExecContext(ctx, "SET TRANSACTION ISOLATION LEVEL READ COMMITTED"); err != nil {
		return result, fmt.Errorf("set finance transaction isolation: %w", err)
	}
	value, err := run(ctx, tx)
	if err != nil {
		return result, err
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	committed = true
	return value, nil
}

func financeAccounts(c *ent.Client, id uint32, kind string) *ent.UserQuery {
	return c.User.Query().Where(user.IDEQ(id), user.TenantIDEQ(0), user.UserTypeEQ(kind), user.DeletedAtIsNil())
}

func financeCustomerExists(ctx context.Context, c *ent.Client, id uint64) error {
	if id == 0 || id > math.MaxUint32 {
		return pb.ErrorFinanceErrorReasonNotFound("用户不存在")
	}
	ok, err := financeAccounts(c, uint32(id), appjwt.UserTypeCustomer).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return pb.ErrorFinanceErrorReasonNotFound("用户不存在")
	}
	return nil
}

func financeActor(ctx context.Context, c *ent.Client, id uint32, kind string) error {
	ok, err := financeAccounts(c, id, kind).Where(user.StatusEQ(user.StatusNormal)).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return biz.CustomerError("FORBIDDEN")
	}
	return nil
}

// lockFinanceAccount serializes all writers of a customer's ledger before they read its sum.
func lockFinanceAccount(ctx context.Context, tx *ent.Tx, id uint64) error {
	if id == 0 || id > math.MaxUint32 {
		return pb.ErrorFinanceErrorReasonNotFound("用户不存在")
	}
	_, err := financeAccounts(tx.Client(), uint32(id), appjwt.UserTypeCustomer).ForUpdate().OnlyID(ctx)
	if ent.IsNotFound(err) {
		return pb.ErrorFinanceErrorReasonNotFound("用户不存在")
	}
	return err
}

// financeMutation persists the exact first response in the same transaction as the write.
// Target ownership is checked before replays, with transition preconditions evaluated on fresh writes.
func financeMutation[T proto.Message](ctx context.Context, r *FinanceRepo, actor uint32, kind, action string, request proto.Message, response T,
	authorize func(context.Context, *ent.Tx) error, write func(context.Context, *ent.Tx) (T, error),
) (T, error) {
	var zero T
	normalized, err := idempotency.NormalizeProto(request)
	if err != nil {
		return zero, err
	}
	return financeTransaction(ctx, r.client, func(ctx context.Context, tx *ent.Tx) (T, error) {
		repo, err := NewIdempotencyRepo(tx)
		if err != nil {
			return zero, err
		}
		identity := idempotency.Identity{Kind: kind, ID: uint64(actor)}
		result, err := biz.Idempotent(ctx, r.receipt, repo, identity, action, normalized, func(ctx context.Context) error {
			if err := financeActor(ctx, tx.Client(), actor, kind); err != nil {
				return err
			}
			if authorize != nil {
				return authorize(ctx, tx)
			}
			return nil
		}, func(ctx context.Context) ([]byte, error) {
			if err := r.checkWrite(ctx, tx); err != nil {
				return nil, err
			}
			value, err := write(ctx, tx)
			if err != nil {
				return nil, err
			}
			return proto.Marshal(value)
		})
		if err != nil {
			return zero, err
		}
		if result.Replayed {
			if err = r.checkWrite(ctx, tx); err != nil {
				return zero, err
			}
		}
		if err = proto.Unmarshal(result.Result, response); err != nil {
			return zero, err
		}
		return response, nil
	})
}

type financeAudit struct {
	Event      string `json:"event"`
	UserID     uint64 `json:"userId,string,omitempty"`
	OrderID    uint64 `json:"orderId,string,omitempty"`
	LedgerID   uint64 `json:"ledgerId,string,omitempty"`
	FromStatus string `json:"fromStatus,omitempty"`
	Status     string `json:"status,omitempty"`
	Amount     string `json:"amount,omitempty"`
	Revision   uint64 `json:"revision,string,omitempty"`
	Enabled    *bool  `json:"enabled,omitempty"`
}

// persistFinanceAudit records the committed business event independently of transport attempt logs.
func persistFinanceAudit(ctx context.Context, tx *ent.Tx, operator uint32, resource string, id uint64, action operationauditlog.Action, now time.Time, event financeAudit) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return tx.OperationAuditLog.Create().SetTenantID(0).SetUserID(operator).
		SetResourceType(resource).SetResourceID(strconv.FormatUint(id, 10)).
		SetAction(action).SetSensitiveLevel(operationauditlog.SensitiveLevelInternal).SetSuccess(true).
		SetAfterData(string(payload)).SetCreatedAt(now).Exec(ctx)
}
