package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/order"
	"cdn-go/app/license/service/internal/data/ent/paymentwallet"
	"cdn-go/app/license/service/internal/data/ent/storeaccount"
	"cdn-go/app/license/service/internal/data/ent/storepackage"
	"cdn-go/app/license/service/internal/data/ent/template"
	"cdn-go/pkg/idempotency"
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

type StoreRepo struct{ data *Data }

func NewStoreRepo(d *Data) *StoreRepo         { return &StoreRepo{d} }
func (r *StoreRepo) Secrets() biz.SecretStore { return r.data.secrets }
func (r *StoreRepo) transaction(ctx context.Context, work func(*ent.Tx) error) error {
	return NewAdminRepo(r.data).transaction(ctx, work)
}
func orderDTO(o *ent.Order) *pb.Order {
	d := &pb.Order{Id: o.ID, Number: o.Number, Kind: string(o.Kind), Status: string(o.Status), CustomerId: o.CustomerID, StorePackageId: o.StorePackageID, TemplateId: o.TemplateID, PaymentWalletId: o.PaymentWalletID, DurationDays: uint32(o.DurationDays), NodeLimit: uint32(o.NodeLimit), GraceDays: uint32(o.GraceDays), OfflineLeaseHours: uint32(o.OfflineLeaseHours), Features: o.Features, Currency: string(o.Currency), Network: string(o.Network), WalletAddress: o.WalletAddress, AmountDue: o.AmountDue.String(), Reason: o.Reason, ExpiresAt: timestamppb.New(o.ExpiresAt), CreatedAt: timestamppb.New(o.CreatedAt)}
	if o.LicenseID != nil {
		d.LicenseId = *o.LicenseID
	}
	if o.ReviewerID != nil {
		d.ReviewerId = *o.ReviewerID
	}
	if o.TransactionHash != nil {
		d.TransactionHash = *o.TransactionHash
	}
	if o.AmountReceived != nil {
		d.AmountReceived = o.AmountReceived.String()
	}
	if o.ReviewedAt != nil {
		d.ReviewedAt = timestamppb.New(*o.ReviewedAt)
	}
	return d
}
func (r *StoreRepo) WithOrderTransaction(ctx context.Context, work func(biz.OrderTx) error) (err error) {
	tx, err := r.data.Client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			err = errors.Join(err, tx.Rollback())
		}
		if ent.IsConstraintError(err) {
			err = biz.AdminError("RESOURCE_CONFLICT")
		}
	}()
	cache, err := NewIdempotencyRepo(tx)
	if err != nil {
		return err
	}
	if err = work(&orderTx{tx, cache}); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = tx.Commit()
	done = err == nil
	return err
}

type orderTx struct {
	tx    *ent.Tx
	cache *IdempotencyRepo
}

func (t *orderTx) Idempotency() idempotency.Repository { return t.cache }
func (t *orderTx) Authorize(ctx context.Context, who biz.StoreIdentity) error {
	if who.AccountID == 0 || who.CustomerID == 0 {
		return biz.AdminError("UNAUTHENTICATED")
	}
	_, err := t.tx.StoreAccount.Query().Where(storeaccount.AccountIDEQ(who.AccountID), storeaccount.CustomerIDEQ(who.CustomerID), storeaccount.EmailVerifiedAtNotNil()).ForShare().Only(ctx)
	return readError(err)
}
func (t *orderTx) Order(ctx context.Context, id, customer uint64) (*pb.Order, error) {
	q := t.tx.Order.Query().Where(order.IDEQ(id))
	if customer != 0 {
		q.Where(order.CustomerIDEQ(customer))
	}
	o, err := q.ForUpdate().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return orderDTO(o), nil
}
func (t *orderTx) License(ctx context.Context, id, customer uint64) (*pb.License, error) {
	l, err := t.tx.License.Query().Where(license.IDEQ(id), license.CustomerIDEQ(customer)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return licenseDTO(l), nil
}
func (t *orderTx) Create(ctx context.Context, who biz.StoreIdentity, r *pb.CreateOrderRequest, now time.Time, timeout time.Duration) (*pb.Order, error) {
	p, err := t.tx.StorePackage.Query().Where(storepackage.IDEQ(r.StorePackageId), storepackage.EnabledEQ(true)).ForShare().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	if _, err = biz.StoreAmount(p.Price.String()); err != nil {
		return nil, err
	}
	w, err := t.tx.PaymentWallet.Query().Where(paymentwallet.IDEQ(r.PaymentWalletId), paymentwallet.EnabledEQ(true)).ForShare().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	a, err := t.tx.Template.Query().Where(template.IDEQ(p.TemplateID)).ForShare().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	if !a.Enabled {
		return nil, biz.AdminError("TEMPLATE_DISABLED")
	}
	kind := order.KindPURCHASE
	if r.RenewLicenseId != 0 {
		l, err := t.License(ctx, r.RenewLicenseId, who.CustomerID)
		if err != nil {
			return nil, err
		}
		if !biz.MatchingEntitlements(l, a.NodeLimit, a.Features) || l.Status == pb.LicenseStatus_LICENSE_STATUS_REVOKED {
			return nil, biz.AdminError("LICENSE_STATE_INVALID")
		}
		kind = order.KindRENEWAL
	}
	u := t.tx.Order.Create().SetNumber(uuid.NewString()).SetKind(kind).SetCustomerID(who.CustomerID).SetStorePackageID(p.ID).SetTemplateID(a.ID).SetPaymentWalletID(w.ID).SetDurationDays(a.DurationDays).SetNodeLimit(a.NodeLimit).SetGraceDays(a.GraceDays).SetOfflineLeaseHours(a.OfflineLeaseHours).SetFeatures(a.Features).SetCurrency(order.Currency(p.Currency)).SetNetwork(order.Network(w.Network)).SetWalletAddress(w.Address).SetAmountDue(p.Price).SetExpiresAt(now.Add(timeout))
	if r.RenewLicenseId != 0 {
		u.SetLicenseID(r.RenewLicenseId)
	}
	row, err := u.Save(ctx)
	if err != nil {
		return nil, err
	}
	return orderDTO(row), nil
}
func (t *orderTx) Save(ctx context.Context, o *pb.Order) error {
	u := t.tx.Order.UpdateOneID(o.Id).SetStatus(order.Status(o.Status)).SetReason(o.Reason)
	if o.TransactionHash != "" {
		u.SetTransactionHash(o.TransactionHash)
	}
	if o.LicenseId != 0 {
		u.SetLicenseID(o.LicenseId)
	}
	if o.ReviewerId != 0 {
		u.SetReviewerID(o.ReviewerId)
	}
	if o.ReviewedAt != nil {
		u.SetReviewedAt(o.ReviewedAt.AsTime())
	}
	if o.AmountReceived != "" {
		a, err := parseAmount(o.AmountReceived)
		if err != nil {
			return err
		}
		u.SetAmountReceived(a)
	}
	return u.Exec(ctx)
}
func (t *orderTx) SaveRenewal(ctx context.Context, l *pb.License) error {
	u := t.tx.License.UpdateOneID(l.Id).SetDurationDays(l.DurationDays).SetRevision(l.Revision)
	if l.ExpiresAt != nil {
		u.SetExpiresAt(l.ExpiresAt.AsTime())
	}
	return u.Exec(ctx)
}
func (t *orderTx) Grant(ctx context.Context, o *pb.Order) (uint64, error) {
	l, err := t.tx.License.Create().SetCustomerID(o.CustomerId).SetTemplateID(o.TemplateId).SetDurationDays(int32(o.DurationDays)).SetNodeLimit(int32(o.NodeLimit)).SetGraceDays(int32(o.GraceDays)).SetOfflineLeaseHours(int32(o.OfflineLeaseHours)).SetFeatures(o.Features).Save(ctx)
	if err != nil {
		return 0, err
	}
	return l.ID, nil
}
func (t *orderTx) Audit(ctx context.Context, actor uint64, action string, o *pb.Order) error {
	return audit(ctx, t.tx, actor, action, o.Reason, o.LicenseId, o.CustomerId, map[string]string{"order_id": uintString(o.Id), "status": o.Status})
}
