package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackageterm"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/encoding/protojson"
)

type PackageChangeResourceError struct {
	Violations []biz.PackageChangeViolation
}

func (*PackageChangeResourceError) Error() string {
	return "目标套餐不能承载当前使用的资源"
}
func (e *PackageChangeResourceError) Unwrap() error {
	return kerrors.Conflict("PACKAGE_CHANGE_RESOURCES_UNSUPPORTED", e.Error())
}

// ApplyTx runs inside the portal's licensed, idempotent finance transaction.
// R-PKG-16–19：库存、余额账户、套餐依序加锁，再重算并提交全部成交事实。
func (r *PackageChangeRepo) ApplyTx(ctx context.Context, tx *ent.Tx, actor PackageChangeActor, req PackageChangeRequest) (*PackageChangeResult, error) {
	if tx == nil {
		return nil, packageChangeInvalid()
	}
	if err := validatePackageChangeRequest(actor, req, true); err != nil {
		return nil, err
	}
	if err := r.purchase.nodes.lockInventoryTx(ctx, tx); err != nil {
		return nil, err
	}
	client := tx.Client()
	pkg, err := scopedChangePackage(ctx, client, actor, req.UserPackageID)
	if err != nil {
		return nil, err
	}
	if err = lockFinanceAccount(ctx, tx, pkg.UserID); err != nil {
		return nil, err
	}
	pkg, err = r.purchase.entitlements.LockPackageForEntitlementsTx(ctx, tx, uint32(pkg.UserID), pkg.ID)
	if err != nil {
		return nil, err
	}
	if err = writableUserPackage(pkg, pkg.Revision); err != nil {
		return nil, err
	}
	prepared, err := r.prepare(ctx, client, pkg, req, r.purchase.purchaseTime())
	if err != nil {
		return nil, err
	}
	preview := &prepared.preview
	if len(preview.Violations) > 0 {
		return nil, &PackageChangeResourceError{Violations: preview.Violations}
	}
	matches, err := biz.MatchPackageChangeConfirmation(r.purchase.keys, packageChangeScope(actor, *preview), preview.Quote, req.Confirmation)
	if err != nil {
		return nil, err
	}
	if !matches || req.Revision != preview.Revision {
		if err = r.signPreview(actor, preview); err != nil {
			return nil, err
		}
		return nil, &PackageChangeQuoteChangedError{Preview: preview}
	}
	return r.settle(ctx, tx, actor, pkg, prepared)
}

func (r *PackageChangeRepo) settle(ctx context.Context, tx *ent.Tx, actor PackageChangeActor, pkg *ent.UserPackage, prepared preparedPackageChange) (*PackageChangeResult, error) {
	quote := prepared.preview.Quote
	now := quote.CalculatedAt
	order, err := r.settleOrder(ctx, tx, actor, pkg, prepared)
	if err != nil {
		return nil, err
	}
	if err = closePackageChangeTerms(ctx, tx, pkg.ID, quote); err != nil {
		return nil, err
	}
	term, err := recordPackageTerm(ctx, tx, pkg.ID, order.ID,
		packagePurchaseTerm{source: userpackageterm.SourceCHANGE, start: now, end: pkg.ExpiresAt}, quote.TermAmount)
	if err != nil {
		return nil, err
	}
	next, err := applyPackageChangeSnapshot(ctx, tx, pkg, prepared)
	if err != nil {
		return nil, err
	}
	if err = recordPackageUsageQuotaTx(ctx, tx, next.ID, now, prepared.snapshot.TrafficQuotaBytes); err != nil {
		return nil, err
	}
	next, err = r.purchase.packages.refreshPackageUsageForChangeTx(ctx, tx, next, now)
	if err != nil {
		return nil, err
	}
	change, err := recordPackageChange(ctx, tx, actor, pkg, next, order.ID, prepared.preview)
	if err != nil {
		return nil, err
	}
	if prepared.preview.Mode == PackageChangeModeNone {
		if err = recordPackageChangeConfig(ctx, tx, pkg, next, now); err != nil {
			return nil, err
		}
	} else if err = r.switcher.BeginTx(ctx, tx, change); err != nil {
		return nil, err
	}
	summary, err := r.purchase.packages.adminPackageDTO(ctx, tx.Client(), next)
	if err != nil {
		return nil, err
	}
	orderView, err := orderDTO(order)
	if err != nil {
		return nil, err
	}
	return &PackageChangeResult{Package: summary, Order: orderView, Term: term, Change: change}, nil
}

func (r *PackageChangeRepo) settleOrder(ctx context.Context, tx *ent.Tx, actor PackageChangeActor, pkg *ent.UserPackage, prepared preparedPackageChange) (*ent.Order, error) {
	quote := prepared.preview.Quote
	snapshot := packageChangeOrderSnapshot{
		packagePurchaseSnapshot: packagePurchaseSnapshot{
			Action: string(order.TypePACKAGE_CHANGE), PlanID: prepared.plan.ID, PlanName: prepared.plan.Name,
			UserPackageID: pkg.ID, PackageName: pkg.Name, Period: marketingPeriodCode(quote.Period),
			StartsAt: quote.CalculatedAt, EndsAt: pkg.ExpiresAt, OperatorID: actor.OperatorID,
		},
		FromPlanID: pkg.PlanID, Change: &quote,
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	row, err := r.purchase.finance.CompleteOrderTx(ctx, tx, FinanceSettlement{
		UserID: uint32(pkg.UserID), OperatorID: actor.OperatorID, Kind: order.TypePACKAGE_CHANGE,
		Original: quote.ChargedAmount, Payable: quote.ChargedAmount, Snapshot: raw,
	})
	if err != nil {
		return nil, err
	}
	if quote.RefundedAmount.Decimal().IsPositive() {
		ledger, err := appendBalanceTxn(ctx, tx, balanceEntry{
			userID: pkg.UserID, operator: actor.OperatorID, orderID: &row.ID, kind: balancetxn.TypeREFUND,
			amount: quote.RefundedAmount, key: fmt.Sprintf("package-change-refund:%d", row.ID), now: row.CreatedAt,
		})
		if err != nil {
			return nil, err
		}
		event := financeAudit{Event: "PACKAGE_CHANGE_REFUND", UserID: row.UserID, OrderID: row.ID,
			LedgerID: ledger.ID, Amount: quote.RefundedAmount.String()}
		if err = persistFinanceAudit(ctx, tx, actor.OperatorID, "cdn_balance_txn", ledger.ID,
			operationauditlog.ActionCreate, row.CreatedAt, event); err != nil {
			return nil, err
		}
	}
	return row, nil
}

func closePackageChangeTerms(ctx context.Context, tx *ent.Tx, packageID uint64, quote biz.PackageChangeQuote) error {
	ids := make([]uint64, 0, len(quote.Terms))
	for _, term := range quote.Terms {
		ids = append(ids, term.ID)
	}
	count, err := tx.UserPackageTerm.Update().Where(userpackageterm.IDIn(ids...), userpackageterm.UserPackageIDEQ(packageID),
		userpackageterm.ClosedAtIsNil(), userpackageterm.EndsAtGT(quote.CalculatedAt)).SetClosedAt(quote.CalculatedAt).Save(ctx)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return invalidPackageChangeTerm()
	}
	return nil
}

func applyPackageChangeSnapshot(ctx context.Context, tx *ent.Tx, pkg *ent.UserPackage, prepared preparedPackageChange) (*ent.UserPackage, error) {
	snapshot, err := protojson.Marshal(prepared.snapshot)
	if err != nil {
		return nil, err
	}
	plan := prepared.plan
	update := tx.UserPackage.UpdateOne(pkg).SetPlanID(plan.ID).SetPlanSnapshotJSON(snapshot).
		SetLineGroupID(plan.LineGroupID).SetLineFqdn(prepared.newFQDN).AddRevision(1)
	if plan.BackupLineGroupID == nil {
		update.ClearBackupLineGroupID()
	} else {
		update.SetBackupLineGroupID(*plan.BackupLineGroupID)
	}
	if prepared.preview.Mode == PackageChangeModePrimary {
		update.AddDNSEpoch(1)
	}
	return update.Save(ctx)
}

func recordPackageChange(ctx context.Context, tx *ent.Tx, actor PackageChangeActor, previous, next *ent.UserPackage, orderID uint64, preview PackageChangePreview) (*ent.PackageChange, error) {
	quote := preview.Quote
	raw, err := json.Marshal(quote)
	if err != nil {
		return nil, err
	}
	status := packagechange.StatusCOMPLETED
	if preview.Mode != PackageChangeModeNone {
		status = packagechange.StatusPUBLISHING
	}
	lineChanged := previous.LineGroupID != next.LineGroupID || backupLineValue(previous.BackupLineGroupID) != backupLineValue(next.BackupLineGroupID)
	return tx.PackageChange.Create().SetUserPackageID(next.ID).SetUserID(next.UserID).SetOrderID(orderID).
		SetOperatorID(actor.OperatorID).SetFromPlanID(previous.PlanID).SetToPlanID(next.PlanID).
		SetOldLineGroupID(previous.LineGroupID).SetNewLineGroupID(next.LineGroupID).
		SetNillableOldBackupLineGroupID(previous.BackupLineGroupID).SetNillableNewBackupLineGroupID(next.BackupLineGroupID).
		SetOldLineFqdn(previous.LineFqdn).SetNewLineFqdn(next.LineFqdn).
		SetMode(packagechange.Mode(preview.Mode)).SetStatus(status).SetLineChanged(lineChanged).
		SetRemainingValue(quote.RemainingValue).SetNewCost(quote.NewCost).SetChargedAmount(quote.ChargedAmount).
		SetRefundedAmount(quote.RefundedAmount).SetWaived(quote.Waived).SetQuoteJSON(raw).
		SetCreatedAt(quote.CalculatedAt).SetUpdatedAt(quote.CalculatedAt).Save(ctx)
}

func recordPackageChangeConfig(ctx context.Context, tx *ent.Tx, previous, next *ent.UserPackage, now time.Time) error {
	var nodes []uint64
	groups := unionDNSIDs(packageLineIDs(previous), packageLineIDs(next))
	if err := tx.LineMember.Query().Where(linemember.LineGroupIDIn(groups...)).Select(linemember.FieldNodeID).Scan(ctx, &nodes); err != nil {
		return err
	}
	behind, err := lineL2Members(ctx, tx.Client(), groups)
	if err != nil {
		return err
	}
	nodes = unionDNSIDs(nodes, behind)
	return RecordConfigChangeTx(ctx, tx, "user_package", next.ID, "PACKAGE_CHANGED", nodes, now)
}
