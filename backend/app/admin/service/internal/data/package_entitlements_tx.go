package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/trafficpack"
	"cdn-go/app/admin/service/internal/data/ent/upgradepack"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/app/admin/service/internal/data/ent/usertrafficpack"
	"cdn-go/app/admin/service/internal/data/ent/userupgradepack"
	"cdn-go/pkg/money"

	"google.golang.org/protobuf/encoding/protojson"
)

// LockPackageForEntitlementsTx takes the package row lock shared by fulfillment
// and metering. M5-07 can call it before reading or updating its monthly ledger.
func (r *PackageEntitlementsRepo) LockPackageForEntitlementsTx(ctx context.Context, tx *ent.Tx, owner uint32, packageID uint64) (*ent.UserPackage, error) {
	if owner == 0 || !biz.ValidNodeID(packageID) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	query := tx.UserPackage.Query().Where(userpackage.IDEQ(packageID),
		userpackage.UserIDEQ(uint64(owner)), userpackage.StatusNEQ(userpackage.StatusDELETED))
	if r.nodes.driver == "postgres" {
		query.ForUpdate()
	}
	pkg, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	return pkg, err
}

func packageTermContains(p *ent.UserPackage, at time.Time) bool {
	return !at.Before(p.StartedAt) && at.Before(p.ExpiresAt)
}

func packNotApplicable() error {
	return pb.ErrorPackageEntitlementsErrorReasonNotApplicable("该商品当前不适用于此用户套餐")
}

type EntitlementPurchase struct {
	UserID        uint32
	UserPackageID uint64
	PackID        uint64
}

type packPurchaseLock struct {
	tx          *ent.Tx
	userPackage *ent.UserPackage
	purchasedAt time.Time
}

func (r *PackageEntitlementsRepo) preparePackPurchase(ctx context.Context, tx *ent.Tx, input EntitlementPurchase) (packPurchaseLock, error) {
	if !biz.ValidNodeID(input.PackID) {
		return packPurchaseLock{}, entitlementNotFound()
	}
	pkg, err := r.LockPackageForEntitlementsTx(ctx, tx, input.UserID, input.UserPackageID)
	if err != nil {
		return packPurchaseLock{}, err
	}
	now := r.nodes.Now().UTC().Truncate(time.Microsecond)
	if !packageTermContains(pkg, now) {
		return packPurchaseLock{}, packNotApplicable()
	}
	return packPurchaseLock{tx: tx, userPackage: pkg, purchasedAt: now}, nil
}

type PreparedUpgradePack struct {
	purchase packPurchaseLock
	product  *ent.UpgradePack
}

func (p *PreparedUpgradePack) Price() money.Amount { return p.product.Price }

// PrepareUpgradePackTx locks the sale fields for pricing and fulfillment in the
// same checkout transaction. The caller handles the order, payment and idempotency.
func (r *PackageEntitlementsRepo) PrepareUpgradePackTx(ctx context.Context, tx *ent.Tx, input EntitlementPurchase) (*PreparedUpgradePack, error) {
	purchase, err := r.preparePackPurchase(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	query := tx.UpgradePack.Query().Where(upgradepack.IDEQ(input.PackID))
	if r.nodes.driver == "postgres" {
		query.ForShare()
	}
	product, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, entitlementNotFound()
	}
	if err != nil {
		return nil, err
	}
	if !product.Enabled || !biz.PackAppliesToPlan(purchase.userPackage.PlanID, product.PlanIds) {
		return nil, packNotApplicable()
	}
	return &PreparedUpgradePack{purchase: purchase, product: product}, nil
}

type PreparedTrafficPack struct {
	purchase  packPurchaseLock
	product   *ent.TrafficPack
	expiresAt time.Time
}

func (p *PreparedTrafficPack) Price() money.Amount { return p.product.Price }

// PrepareTrafficPackTx holds the same package and catalog locks through checkout.
func (r *PackageEntitlementsRepo) PrepareTrafficPackTx(ctx context.Context, tx *ent.Tx, input EntitlementPurchase) (*PreparedTrafficPack, error) {
	purchase, err := r.preparePackPurchase(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	query := tx.TrafficPack.Query().Where(trafficpack.IDEQ(input.PackID))
	if r.nodes.driver == "postgres" {
		query.ForShare()
	}
	product, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, entitlementNotFound()
	}
	if err != nil {
		return nil, err
	}
	if !product.Enabled || !biz.PackAppliesToPlan(purchase.userPackage.PlanID, product.PlanIds) {
		return nil, packNotApplicable()
	}
	expires, err := biz.TrafficPackExpiration(purchase.purchasedAt, product.ValidDays)
	if err != nil {
		return nil, err
	}
	return &PreparedTrafficPack{purchase: purchase, product: product, expiresAt: expires}, nil
}

func readActiveUpgrades(ctx context.Context, c *ent.Client, p *ent.UserPackage, at time.Time) ([]biz.PackageUpgrade, error) {
	if !packageTermContains(p, at) {
		return nil, nil
	}
	rows, err := c.UserUpgradePack.Query().Where(userupgradepack.UserPackageIDEQ(p.ID),
		userupgradepack.UserIDEQ(p.UserID), userupgradepack.PurchasedAtLTE(at)).All(ctx)
	if err != nil {
		return nil, err
	}
	grants := make([]biz.PackageUpgrade, 0, len(rows))
	for _, row := range rows {
		grants = append(grants, biz.PackageUpgrade{Type: upgradePackType(string(row.Type)), Quantity: row.Quantity})
	}
	return grants, nil
}

func soldPackageBaseSnapshot(p *ent.UserPackage) (*pb.UserPackageSnapshot, error) {
	snapshot := &pb.UserPackageSnapshot{}
	if err := protojson.Unmarshal(p.PlanSnapshotJSON, snapshot); err != nil {
		return nil, fmt.Errorf("decode user package %d snapshot: %w", p.ID, err)
	}
	return snapshot, nil
}

// UpgradeQuotaTx returns the current grant increments for R-PKG-14 and U-069.
// Callers apply these increments to the current or proposed plan snapshot.
func (r *PackageEntitlementsRepo) UpgradeQuotaTx(ctx context.Context, tx *ent.Tx, owner uint32, packageID uint64) (biz.PackageUpgradeQuota, error) {
	p, err := r.LockPackageForEntitlementsTx(ctx, tx, owner, packageID)
	if err != nil {
		return biz.PackageUpgradeQuota{}, err
	}
	grants, err := readActiveUpgrades(ctx, tx.Client(), p, r.nodes.Now())
	if err != nil {
		return biz.PackageUpgradeQuota{}, err
	}
	return biz.SumPackageUpgrades(grants)
}

// GrantUpgradePackTx snapshots the purchased right and updates the stored
// increments. M5-06 commits the order, debit and grant together.
func (r *PackageEntitlementsRepo) GrantUpgradePackTx(ctx context.Context, tx *ent.Tx, prepared *PreparedUpgradePack, orderID uint64) (*ent.UserUpgradePack, error) {
	if prepared == nil || prepared.purchase.tx != tx || !biz.ValidNodeID(orderID) {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("升级包履约参数无效")
	}
	p := prepared.purchase.userPackage
	product := prepared.product
	grants, err := readActiveUpgrades(ctx, tx.Client(), p, prepared.purchase.purchasedAt)
	if err != nil {
		return nil, err
	}
	grants = append(grants, biz.PackageUpgrade{Type: upgradePackType(string(product.Type)), Quantity: product.Quantity})
	added, err := biz.SumPackageUpgrades(grants)
	if err != nil {
		return nil, err
	}
	base, err := soldPackageBaseSnapshot(p)
	if err != nil {
		return nil, err
	}
	if _, err = added.ApplyTo(base); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(added)
	if err != nil {
		return nil, err
	}

	sold, err := tx.UserUpgradePack.Create().SetUserPackageID(p.ID).SetUserID(p.UserID).SetUpgradePackID(product.ID).
		SetOrderID(orderID).SetName(product.Name).SetType(userupgradepack.Type(product.Type)).
		SetQuantity(product.Quantity).SetPurchasedAt(prepared.purchase.purchasedAt).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = tx.UserPackage.UpdateOneID(p.ID).SetExtraQuotaJSON(raw).Exec(ctx); err != nil {
		return nil, err
	}
	return sold, nil
}

// GrantTrafficPackTx fixes the balance and expiration at purchase (R-PKG-09, U-069).
func (r *PackageEntitlementsRepo) GrantTrafficPackTx(ctx context.Context, tx *ent.Tx, prepared *PreparedTrafficPack, orderID uint64) (*ent.UserTrafficPack, error) {
	if prepared == nil || prepared.purchase.tx != tx || !biz.ValidNodeID(orderID) {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("流量包履约参数无效")
	}
	p := prepared.purchase.userPackage
	product := prepared.product
	return tx.UserTrafficPack.Create().SetUserPackageID(p.ID).SetUserID(p.UserID).SetTrafficPackID(product.ID).
		SetOrderID(orderID).SetName(product.Name).SetTrafficBytes(product.TrafficBytes).SetRemainingBytes(product.TrafficBytes).
		SetPurchasedAt(prepared.purchase.purchasedAt).SetExpiresAt(prepared.expiresAt).Save(ctx)
}

type PackageTrafficCharge struct {
	UserID        uint32
	UserPackageID uint64
	OccurredAt    time.Time
	MonthlyQuota  int64
	MonthlyUsed   int64
	UsageBytes    int64
}

// ConsumePackageTrafficTx allocates one metering increment and persists its
// pack debits. M5-07 must validate the event against the authoritative term
// history, including any expired interval before renewal, in this transaction.
// The current instance range check is only an outer bound. The caller also
// owns event idempotency, the month and the preceding monthly debits.
func (r *PackageEntitlementsRepo) ConsumePackageTrafficTx(ctx context.Context, tx *ent.Tx, input PackageTrafficCharge) (biz.PackageTrafficAllocation, error) {
	pkg, err := r.LockPackageForEntitlementsTx(ctx, tx, input.UserID, input.UserPackageID)
	if err != nil {
		return biz.PackageTrafficAllocation{}, err
	}
	if !packageTermContains(pkg, input.OccurredAt) {
		return biz.PackageTrafficAllocation{}, packNotApplicable()
	}

	var balances []biz.TrafficPackBalance
	if input.MonthlyQuota > 0 && input.MonthlyUsed >= 0 && input.UsageBytes >= max(input.MonthlyQuota-input.MonthlyUsed, 0) {
		rows, err := tx.UserTrafficPack.Query().Where(usertrafficpack.UserPackageIDEQ(pkg.ID), usertrafficpack.UserIDEQ(pkg.UserID),
			usertrafficpack.PurchasedAtLTE(input.OccurredAt), usertrafficpack.ExpiresAtGT(input.OccurredAt), usertrafficpack.RemainingBytesGT(0)).All(ctx)
		if err != nil {
			return biz.PackageTrafficAllocation{}, err
		}
		balances = make([]biz.TrafficPackBalance, 0, len(rows))
		for _, row := range rows {
			balances = append(balances, biz.TrafficPackBalance{
				ID: row.ID, PurchasedAt: row.PurchasedAt, ExpiresAt: row.ExpiresAt, RemainingBytes: row.RemainingBytes,
			})
		}
	}
	allocation, err := biz.AllocatePackageTraffic(input.MonthlyQuota, input.MonthlyUsed, input.UsageBytes, input.OccurredAt, balances)
	if err != nil {
		return biz.PackageTrafficAllocation{}, err
	}
	for _, debit := range allocation.PackDebits {
		err = tx.UserTrafficPack.UpdateOneID(debit.PackID).
			Where(usertrafficpack.UserPackageIDEQ(pkg.ID), usertrafficpack.UserIDEQ(pkg.UserID), usertrafficpack.RemainingBytesGTE(debit.Bytes)).
			AddRemainingBytes(-debit.Bytes).Exec(ctx)
		if ent.IsNotFound(err) {
			return biz.PackageTrafficAllocation{}, entitlementRevisionConflict()
		}
		if err != nil {
			return biz.PackageTrafficAllocation{}, err
		}
	}
	return allocation, nil
}
