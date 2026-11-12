package data

import (
	"context"
	"encoding/json"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/upgradepack"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/app/admin/service/internal/data/ent/userpackageterm"
	"cdn-go/pkg/crypto"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/money"

	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	packageCheckout = "package:checkout"
	packageAssign   = "package:assign"
	packageExtend   = "package:extend"
)

type PackagePurchaseRepo struct {
	nodes        *NodeRepo
	packages     *UserPackageRepo
	finance      *FinanceRepo
	marketing    *MarketingRepo
	entitlements *PackageEntitlementsRepo
	keys         *crypto.Keyring
}

func NewPackagePurchaseRepo(nodes *NodeRepo, packages *UserPackageRepo, finance *FinanceRepo, marketing *MarketingRepo, entitlements *PackageEntitlementsRepo, keys *crypto.Keyring) *PackagePurchaseRepo {
	return &PackagePurchaseRepo{nodes: nodes, packages: packages, finance: finance, marketing: marketing, entitlements: entitlements, keys: keys}
}

func (r *PackagePurchaseRepo) purchaseTime() time.Time {
	return r.nodes.Now().UTC().Truncate(time.Microsecond)
}

// The finance mutation has already checked the license. Take the inventory
// fence before reading sale state and the account lock before sampling price/time.
func (r *PackagePurchaseRepo) lockPurchaseAccount(ctx context.Context, tx *ent.Tx, owner uint64) error {
	if err := r.nodes.lockInventoryTx(ctx, tx); err != nil {
		return err
	}
	return lockFinanceAccount(ctx, tx, owner)
}

func (r *PackagePurchaseRepo) Checkout(ctx context.Context, owner uint32, req *pb.ConfirmPackagePurchaseRequest) (*pb.PackagePurchaseResult, error) {
	selection, err := normalizePurchaseSelection(req.GetSelection())
	if err != nil {
		return nil, err
	}
	if req.GetConfirmation() == "" {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidConfirmation("请先取得并确认报价")
	}
	if selection.Category != pb.MarketingCategory_MARKETING_CATEGORY_NEW && req.GetName() != "" {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("仅新购可指定套餐名称")
	}
	name, err := normalizePurchaseName(req.GetName())
	if err != nil {
		return nil, err
	}
	normalized := &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: req.GetConfirmation(), Name: name}
	return financeMutation(ctx, r.finance, owner, appjwt.UserTypeCustomer, packageCheckout, normalized, &pb.PackagePurchaseResult{},
		func(ctx context.Context, tx *ent.Tx) error {
			if selection.UserPackageId == 0 {
				return nil
			}
			_, err := readUserPackage(ctx, tx.Client(), selection.UserPackageId, owner)
			return err
		}, func(ctx context.Context, tx *ent.Tx) (*pb.PackagePurchaseResult, error) {
			return r.writeCheckout(ctx, tx, owner, normalized)
		})
}

func (r *PackagePurchaseRepo) writeCheckout(ctx context.Context, tx *ent.Tx, owner uint32, req *pb.ConfirmPackagePurchaseRequest) (*pb.PackagePurchaseResult, error) {
	if err := r.lockPurchaseAccount(ctx, tx, uint64(owner)); err != nil {
		return nil, err
	}
	c := tx.Client()
	if err := financeActor(ctx, c, owner, appjwt.UserTypeCustomer); err != nil {
		return nil, err
	}
	product, err := r.resolvePurchaseProduct(ctx, c, tx, owner, req.Selection)
	if err != nil {
		return nil, err
	}
	var loc *time.Location
	if product.plan != nil {
		loc, err = packageBillingLocation(ctx, c)
		if err != nil {
			return nil, err
		}
	}
	prepared, err := r.marketing.PreparePackagePriceTx(ctx, tx, product.price)
	if err != nil {
		return nil, err
	}
	scope := packageQuoteScope(owner, req.Selection)
	price := prepared.Quote()
	matches, err := biz.MatchPackageQuote(r.keys, scope, price, req.Confirmation)
	if err != nil {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidConfirmation("报价确认值无效，请重新报价").WithCause(err)
	}
	if !matches {
		return nil, packagePriceChanged(r.keys, scope, price)
	}
	return r.fulfillCheckout(ctx, tx, owner, req, product, prepared, loc)
}

type packagePurchaseTerm struct {
	source userpackageterm.Source
	start  time.Time
	end    time.Time
}

// Purchase snapshots retain the product, term and applied discounts as sold.
// The order's immutable snapshot links back to the same instance as the term/grant.
type packagePurchaseSnapshot struct {
	Action        string                 `json:"action"`
	PlanID        uint64                 `json:"planId,string"`
	PlanName      string                 `json:"planName,omitempty"`
	UserPackageID uint64                 `json:"userPackageId,string"`
	PackageName   string                 `json:"packageName"`
	Period        string                 `json:"period,omitempty"`
	StartsAt      time.Time              `json:"startsAt,omitzero"`
	EndsAt        time.Time              `json:"endsAt,omitzero"`
	BillingZone   string                 `json:"billingTimeZone,omitempty"`
	PackID        uint64                 `json:"packId,string,omitempty"`
	PackName      string                 `json:"packName,omitempty"`
	UpgradeType   string                 `json:"upgradeType,omitempty"`
	Quantity      int64                  `json:"quantity,string,omitempty"`
	TrafficBytes  int64                  `json:"trafficBytes,string,omitempty"`
	ValidDays     uint32                 `json:"validDays,omitempty"`
	OperatorID    uint32                 `json:"operatorId,omitempty"`
	Days          uint32                 `json:"days,omitempty"`
	Price         *biz.PackagePriceQuote `json:"price,omitempty"`
}

func (r *PackagePurchaseRepo) fulfillCheckout(ctx context.Context, tx *ent.Tx, owner uint32, req *pb.ConfirmPackagePurchaseRequest, product packagePurchaseProduct, prepared *PreparedPackagePrice, loc *time.Location) (*pb.PackagePurchaseResult, error) {
	price := prepared.Quote()
	snapshot := packagePurchaseSnapshot{Action: string(product.kind), Price: &price}
	pkg := product.pkg
	var term packagePurchaseTerm
	now := r.purchaseTime()
	switch product.kind {
	case order.TypePACKAGE_NEW, order.TypePACKAGE_RENEW:
		var err error
		pkg, term, err = r.fulfillCalendarCheckout(ctx, tx, owner, req, product, now, loc)
		if err != nil {
			return nil, err
		}
		snapshot.PlanName = product.plan.Name
		snapshot.Period = marketingPeriodCode(req.Selection.Period)
		snapshot.StartsAt, snapshot.EndsAt, snapshot.BillingZone = term.start, term.end, loc.String()
	case order.TypeUPGRADE_PACK:
		pack := product.upgrade.product
		snapshot.PackID, snapshot.PackName = pack.ID, pack.Name
		snapshot.UpgradeType, snapshot.Quantity = string(pack.Type), pack.Quantity
		snapshot.StartsAt = product.upgrade.purchase.purchasedAt
	case order.TypeTRAFFIC_PACK:
		pack := product.traffic.product
		snapshot.PackID, snapshot.PackName = pack.ID, pack.Name
		snapshot.TrafficBytes, snapshot.ValidDays = pack.TrafficBytes, pack.ValidDays
		snapshot.StartsAt, snapshot.EndsAt = product.traffic.purchase.purchasedAt, product.traffic.expiresAt
	}
	settled, err := r.settlePackageOrder(ctx, tx, owner, pkg, product.kind, snapshot)
	if err != nil {
		return nil, err
	}
	if err = r.marketing.RecordCouponUsageTx(ctx, tx, prepared, settled.ID); err != nil {
		return nil, err
	}
	result := &pb.PackagePurchaseResult{}
	switch product.kind {
	case order.TypePACKAGE_NEW, order.TypePACKAGE_RENEW:
		result.Term, err = recordPackageTerm(ctx, tx, pkg.ID, settled.ID, term, price.PayableAmount)
	case order.TypeUPGRADE_PACK:
		sold, grantErr := r.entitlements.GrantUpgradePackTx(ctx, tx, product.upgrade, settled.ID)
		if grantErr != nil {
			return nil, grantErr
		}
		result.EntitlementId = sold.ID
	case order.TypeTRAFFIC_PACK:
		sold, grantErr := r.entitlements.GrantTrafficPackTx(ctx, tx, product.traffic, settled.ID)
		if grantErr != nil {
			return nil, grantErr
		}
		result.EntitlementId = sold.ID
	}
	if err != nil {
		return nil, err
	}
	if product.kind == order.TypeTRAFFIC_PACK ||
		product.kind == order.TypeUPGRADE_PACK && product.upgrade.product.Type == upgradepack.TypeTRAFFIC {
		pkg, err = r.packages.refreshPackageUsageTx(ctx, tx, pkg, now)
		if err != nil {
			return nil, err
		}
	}
	result.Order, err = orderDTO(settled)
	if err != nil {
		return nil, err
	}
	views, err := r.packages.packageDNSViews(ctx, tx.Client(), []*ent.UserPackage{pkg}, now, false)
	if err != nil {
		return nil, err
	}
	result.Package, err = userPackageDTO(pkg, now, views[pkg.ID])
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (r *PackagePurchaseRepo) fulfillCalendarCheckout(ctx context.Context, tx *ent.Tx, owner uint32, req *pb.ConfirmPackagePurchaseRequest, product packagePurchaseProduct, now time.Time, loc *time.Location) (*ent.UserPackage, packagePurchaseTerm, error) {
	term := packagePurchaseTerm{source: userpackageterm.SourceNEW, start: now}
	if product.pkg != nil {
		term.source, term.start = userpackageterm.SourceRENEW, packageRenewalStart(product.pkg, now)
	}
	end, err := biz.PackageCalendarEnd(term.start, req.Selection.Period, loc)
	if err != nil {
		return nil, term, err
	}
	term.end = end
	if product.pkg != nil {
		pkg, err := r.packages.extendTermTx(ctx, tx, product.pkg, now, end)
		return pkg, term, err
	}
	input := UserPackageOpening{UserID: owner, PlanID: product.plan.ID, Name: req.Name}
	pkg, err := r.packages.openTermTx(ctx, tx, input, product.plan, term.start, term.end)
	return pkg, term, err
}

func (r *PackagePurchaseRepo) settlePackageOrder(ctx context.Context, tx *ent.Tx, actor uint32, pkg *ent.UserPackage, kind order.Type, snapshot packagePurchaseSnapshot) (*ent.Order, error) {
	snapshot.PlanID, snapshot.UserPackageID, snapshot.PackageName = pkg.PlanID, pkg.ID, pkg.Name
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	input := FinanceSettlement{UserID: uint32(pkg.UserID), OperatorID: actor, Kind: kind, Snapshot: raw}
	if price := snapshot.Price; price != nil {
		input.Original, input.Discount, input.Payable = price.OriginalAmount, price.DiscountAmount, price.PayableAmount
	}
	return r.finance.CompleteOrderTx(ctx, tx, input)
}

func recordPackageTerm(ctx context.Context, tx *ent.Tx, packageID, orderID uint64, term packagePurchaseTerm, amount money.Amount) (*pb.UserPackageTerm, error) {
	row, err := tx.UserPackageTerm.Create().SetUserPackageID(packageID).SetOrderID(orderID).
		SetSource(term.source).SetStartsAt(term.start).SetEndsAt(term.end).SetAmount(amount).Save(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.UserPackageTerm{
		Id: row.ID, UserPackageId: row.UserPackageID, OrderId: row.OrderID,
		Source:   pb.UserPackageTermSource(pb.UserPackageTermSource_value["USER_PACKAGE_TERM_SOURCE_"+string(row.Source)]),
		StartsAt: timestamppb.New(row.StartsAt), EndsAt: timestamppb.New(row.EndsAt), Amount: row.Amount.String(),
	}, nil
}

func (r *PackagePurchaseRepo) Assign(ctx context.Context, actor uint32, req *pb.AdminAssignPackageRequest) (*pb.AdminPackagePurchaseResult, error) {
	if !biz.ValidNodeID(req.GetPlanId()) || !validPurchasePeriod(req.GetPeriod()) {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("请选择套餐方案和有效计费周期")
	}
	name, err := normalizePurchaseName(req.GetName())
	if err != nil {
		return nil, err
	}
	normalized := &pb.AdminAssignPackageRequest{UserId: req.GetUserId(), PlanId: req.GetPlanId(), Period: req.GetPeriod(), Name: name}
	return financeMutation(ctx, r.finance, actor, appjwt.UserTypeAdmin, packageAssign, normalized, &pb.AdminPackagePurchaseResult{},
		func(ctx context.Context, tx *ent.Tx) error {
			return financeCustomerExists(ctx, tx.Client(), normalized.UserId)
		}, func(ctx context.Context, tx *ent.Tx) (*pb.AdminPackagePurchaseResult, error) {
			return r.writeAssign(ctx, tx, actor, normalized)
		})
}

func (r *PackagePurchaseRepo) writeAssign(ctx context.Context, tx *ent.Tx, actor uint32, req *pb.AdminAssignPackageRequest) (*pb.AdminPackagePurchaseResult, error) {
	if err := r.lockPurchaseAccount(ctx, tx, req.UserId); err != nil {
		return nil, err
	}
	c := tx.Client()
	input := UserPackageOpening{UserID: uint32(req.UserId), PlanID: req.PlanId, Name: req.Name, AdminAssigned: true}
	plan, err := r.packages.eligiblePackagePlan(ctx, c, input)
	if err != nil {
		return nil, err
	}
	loc, err := packageBillingLocation(ctx, c)
	if err != nil {
		return nil, err
	}
	start := r.purchaseTime()
	end, err := biz.PackageCalendarEnd(start, req.Period, loc)
	if err != nil {
		return nil, err
	}
	pkg, err := r.packages.openTermTx(ctx, tx, input, plan, start, end)
	if err != nil {
		return nil, err
	}
	snapshot := packagePurchaseSnapshot{
		Action: "ADMIN_ASSIGN", OperatorID: actor, PlanName: plan.Name, Period: marketingPeriodCode(req.Period),
		StartsAt: start, EndsAt: end, BillingZone: loc.String(),
	}
	return r.finishAdminTerm(ctx, tx, actor, pkg, packagePurchaseTerm{source: userpackageterm.SourceADMIN, start: start, end: end}, snapshot)
}

func (r *PackagePurchaseRepo) Extend(ctx context.Context, actor uint32, req *pb.AdminExtendPackageRequest) (*pb.AdminPackagePurchaseResult, error) {
	if !biz.ValidNodeID(req.GetId()) || !biz.ValidNodeID(req.GetRevision()) || req.GetDays() == 0 {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("请选择套餐并填写正整数续期天数")
	}
	normalized := &pb.AdminExtendPackageRequest{Id: req.Id, Revision: req.Revision, Days: req.Days}
	var owner uint64
	return financeMutation(ctx, r.finance, actor, appjwt.UserTypeAdmin, packageExtend, normalized, &pb.AdminPackagePurchaseResult{},
		func(ctx context.Context, tx *ent.Tx) error {
			c := tx.Client()
			pkg, err := readUserPackage(ctx, c, normalized.Id, 0)
			if err != nil {
				return err
			}
			if pkg.Status == userpackage.StatusDELETED {
				return biz.UserPackageError("NOT_FOUND")
			}
			owner = pkg.UserID
			return financeCustomerExists(ctx, c, owner)
		}, func(ctx context.Context, tx *ent.Tx) (*pb.AdminPackagePurchaseResult, error) {
			return r.writeAdminExtend(ctx, tx, actor, owner, normalized)
		})
}

func (r *PackagePurchaseRepo) writeAdminExtend(ctx context.Context, tx *ent.Tx, actor uint32, owner uint64, req *pb.AdminExtendPackageRequest) (*pb.AdminPackagePurchaseResult, error) {
	if err := r.lockPurchaseAccount(ctx, tx, owner); err != nil {
		return nil, err
	}
	pkg, err := r.entitlements.LockPackageForEntitlementsTx(ctx, tx, uint32(owner), req.Id)
	if err != nil {
		return nil, err
	}
	if err = writableUserPackage(pkg, req.Revision); err != nil {
		return nil, err
	}
	now := r.purchaseTime()
	start := packageRenewalStart(pkg, now)
	end, err := biz.PackageManualEnd(start, req.Days)
	if err != nil {
		return nil, err
	}
	pkg, err = r.packages.extendTermTx(ctx, tx, pkg, now, end)
	if err != nil {
		return nil, err
	}
	snapshot := packagePurchaseSnapshot{Action: "ADMIN_EXTEND", OperatorID: actor, Days: req.Days, StartsAt: start, EndsAt: end}
	return r.finishAdminTerm(ctx, tx, actor, pkg, packagePurchaseTerm{source: userpackageterm.SourceADMIN, start: start, end: end}, snapshot)
}

func (r *PackagePurchaseRepo) finishAdminTerm(ctx context.Context, tx *ent.Tx, actor uint32, pkg *ent.UserPackage, term packagePurchaseTerm, snapshot packagePurchaseSnapshot) (*pb.AdminPackagePurchaseResult, error) {
	settled, err := r.settlePackageOrder(ctx, tx, actor, pkg, order.TypeADMIN_ASSIGN, snapshot)
	if err != nil {
		return nil, err
	}
	recorded, err := recordPackageTerm(ctx, tx, pkg.ID, settled.ID, term, money.Amount{})
	if err != nil {
		return nil, err
	}
	order, err := orderDTO(settled)
	if err != nil {
		return nil, err
	}
	adminPackage, err := r.packages.adminPackageDTO(ctx, tx.Client(), pkg)
	if err != nil {
		return nil, err
	}
	return &pb.AdminPackagePurchaseResult{Order: order, Package: adminPackage, Term: recorded}, nil
}
