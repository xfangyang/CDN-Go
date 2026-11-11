package data

import (
	"context"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/packageplanassignment"
	"cdn-go/pkg/crypto"
	appviewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/money"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/encoding/protojson"
)

func validPurchasePeriod(period pb.PackageBillingPeriod) bool {
	return period != pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED &&
		biz.ValidMarketingDuration(pb.MarketingCategory_MARKETING_CATEGORY_NEW, period)
}

func normalizePurchaseSelection(q *pb.PackagePurchaseSelection) (*pb.PackagePurchaseSelection, error) {
	if q == nil {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("请选择购买项目")
	}
	var valid bool
	switch q.Category {
	case pb.MarketingCategory_MARKETING_CATEGORY_NEW:
		valid = biz.ValidNodeID(q.PlanId) && q.UserPackageId == 0 && q.PackId == 0 && validPurchasePeriod(q.Period)
	case pb.MarketingCategory_MARKETING_CATEGORY_RENEW:
		valid = q.PlanId == 0 && biz.ValidNodeID(q.UserPackageId) && q.PackId == 0 && validPurchasePeriod(q.Period)
	case pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK:
		valid = q.PlanId == 0 && biz.ValidNodeID(q.UserPackageId) && biz.ValidNodeID(q.PackId) &&
			q.Period == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED
	}
	if !valid {
		return nil, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐购买参数无效")
	}
	normalized := &pb.PackagePurchaseSelection{
		Category: q.Category, PlanId: q.PlanId, UserPackageId: q.UserPackageId, PackId: q.PackId, Period: q.Period,
	}
	if q.CouponCode != nil {
		code, err := biz.NormalizeCouponCode(*q.CouponCode)
		if err != nil {
			return nil, pb.ErrorPackageMarketingErrorReasonCouponUnavailable("优惠码无效或不适用于本次购买").WithCause(err)
		}
		normalized.CouponCode = &code
	}
	return normalized, nil
}

func normalizePurchaseName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	return biz.PackageName(name)
}

func packageQuoteScope(owner uint32, q *pb.PackagePurchaseSelection) biz.PackageQuoteScope {
	return biz.PackageQuoteScope{
		UserID: owner, Category: q.Category, PlanID: q.PlanId, UserPackageID: q.UserPackageId,
		PackID: q.PackId, Period: q.Period, CouponCode: q.GetCouponCode(),
	}
}

func signedPackageQuote(keys *crypto.Keyring, scope biz.PackageQuoteScope, price biz.PackagePriceQuote) (*pb.PackagePurchaseQuote, error) {
	confirmation, err := biz.IssuePackageQuote(keys, scope, price)
	if err != nil {
		return nil, err
	}
	return &pb.PackagePurchaseQuote{
		OriginalAmount: price.OriginalAmount.Decimal().StringFixed(6), AfterMarketingAmount: price.AfterMarketingAmount.Decimal().StringFixed(6),
		MarketingDiscountAmount: price.Marketing.Amount.Decimal().StringFixed(6), CouponDiscountAmount: price.Coupon.Amount.Decimal().StringFixed(6),
		DiscountAmount: price.DiscountAmount.Decimal().StringFixed(6), PayableAmount: price.PayableAmount.Decimal().StringFixed(6),
		Currency: biz.FinanceCurrency, Confirmation: confirmation,
	}, nil
}

// Keep the new confirmation in the HTTP error metadata and out of ordinary error logs.
type packagePriceChangeError struct{ status *kerrors.Error }

func (e packagePriceChangeError) Error() string { return e.status.Message }
func (e packagePriceChangeError) Unwrap() error { return e.status }

func packagePriceChanged(keys *crypto.Keyring, scope biz.PackageQuoteScope, price biz.PackagePriceQuote) error {
	quote, err := signedPackageQuote(keys, scope, price)
	if err != nil {
		return err
	}
	data, err := protojson.Marshal(quote)
	if err != nil {
		return err
	}
	return packagePriceChangeError{status: pb.ErrorPackagePurchaseErrorReasonPriceChanged("价格已变化，请确认新报价").
		WithMetadata(map[string]string{"quote": string(data)})}
}

func (r *PackagePurchaseRepo) Quote(ctx context.Context, owner uint32, q *pb.PackagePurchaseSelection) (*pb.PackagePurchaseQuote, error) {
	selection, err := normalizePurchaseSelection(q)
	if err != nil {
		return nil, err
	}
	ctx = appviewer.NewSystemViewerContext(ctx)
	c := r.nodes.client
	if err = financeActor(ctx, c, owner, appjwt.UserTypeCustomer); err != nil {
		return nil, err
	}
	product, err := r.resolvePurchaseProduct(ctx, c, nil, owner, selection)
	if err != nil {
		return nil, err
	}
	if product.plan != nil {
		if _, err = packageBillingLocation(ctx, c); err != nil {
			return nil, err
		}
	}
	price, err := r.marketing.QuotePackagePrice(ctx, product.price)
	if err != nil {
		return nil, err
	}
	return signedPackageQuote(r.keys, packageQuoteScope(owner, selection), price)
}

type packagePurchaseProduct struct {
	kind    order.Type
	price   PackagePriceInput
	plan    *ent.PackagePlan
	pkg     *ent.UserPackage
	upgrade *PreparedUpgradePack
	traffic *PreparedTrafficPack
}

// A quote uses ordinary reads. A checkout resolves the same targets inside the
// inventory fence and uses the row locks that also guard fulfillment.
func (r *PackagePurchaseRepo) resolvePurchaseProduct(ctx context.Context, c *ent.Client, tx *ent.Tx, owner uint32, q *pb.PackagePurchaseSelection) (packagePurchaseProduct, error) {
	product := packagePurchaseProduct{price: PackagePriceInput{UserID: owner, Category: q.Category, Duration: q.Period, CouponCode: q.CouponCode}}
	var err error
	switch q.Category {
	case pb.MarketingCategory_MARKETING_CATEGORY_NEW:
		product.kind = order.TypePACKAGE_NEW
		available, err := availablePackagePlans(c, owner).Where(packageplan.IDEQ(q.PlanId)).Exist(ctx)
		if err != nil {
			return product, err
		}
		if !available {
			return product, biz.PackageCatalogError("NOT_FOUND")
		}
		product.plan, err = r.packages.eligiblePackagePlan(ctx, c, UserPackageOpening{UserID: owner, PlanID: q.PlanId})
		if err != nil {
			return product, err
		}
	case pb.MarketingCategory_MARKETING_CATEGORY_RENEW:
		product.kind = order.TypePACKAGE_RENEW
		if tx == nil {
			product.pkg, err = readUserPackage(ctx, c, q.UserPackageId, owner)
		} else {
			product.pkg, err = r.entitlements.LockPackageForEntitlementsTx(ctx, tx, owner, q.UserPackageId)
		}
		if err != nil {
			return product, err
		}
		product.plan, err = renewalSalePlan(ctx, c, owner, product.pkg.PlanID)
		if err != nil {
			return product, err
		}
	case pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK:
		return r.resolvePackProduct(ctx, c, tx, product, q)
	default:
		return product, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐购买参数无效")
	}
	amount := planPeriodPrice(product.plan, q.Period)
	if amount == nil {
		return product, pb.ErrorPackagePurchaseErrorReasonPeriodUnavailable("该方案的所选周期当前未销售")
	}
	product.price.PlanID = product.plan.ID
	product.price.OriginalAmount = *amount
	return product, nil
}

func planPeriodPrice(plan *ent.PackagePlan, period pb.PackageBillingPeriod) *money.Amount {
	switch period {
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH:
		return plan.PriceMonth
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER:
		return plan.PriceQuarter
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR:
		return plan.PriceYear
	default:
		return nil
	}
}

// U-076: renewal eligibility follows the active plan and current assignment.
// Group visibility controls the new-purchase catalog. Fulfillment retains the sold snapshot.
func renewalSalePlan(ctx context.Context, c *ent.Client, owner uint32, id uint64) (*ent.PackagePlan, error) {
	plan, err := c.PackagePlan.Query().Where(packageplan.IDEQ(id), packageplan.EnabledEQ(true),
		packageplan.Or(packageplan.SaleScopeEQ(packageplan.SaleScopePUBLIC),
			packageplan.And(packageplan.SaleScopeEQ(packageplan.SaleScopeASSIGNED),
				packageplan.HasAssignmentsWith(packageplanassignment.UserIDEQ(uint64(owner)))))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.UserPackageError("NOT_AVAILABLE")
	}
	return plan, err
}

func (r *PackagePurchaseRepo) resolvePackProduct(ctx context.Context, c *ent.Client, tx *ent.Tx, product packagePurchaseProduct, q *pb.PackagePurchaseSelection) (packagePurchaseProduct, error) {
	product.kind = order.TypeTRAFFIC_PACK
	if q.Category == pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK {
		product.kind = order.TypeUPGRADE_PACK
	}
	input := EntitlementPurchase{UserID: product.price.UserID, UserPackageID: q.UserPackageId, PackID: q.PackId}
	if tx == nil {
		pkg, amount, err := r.readPackOffer(ctx, c, product.kind, input)
		if err != nil {
			return product, err
		}
		product.pkg, product.price.OriginalAmount = pkg, amount
	} else if product.kind == order.TypeUPGRADE_PACK {
		prepared, err := r.entitlements.PrepareUpgradePackTx(ctx, tx, input)
		if err != nil {
			return product, err
		}
		product.upgrade, product.pkg, product.price.OriginalAmount = prepared, prepared.purchase.userPackage, prepared.Price()
	} else {
		prepared, err := r.entitlements.PrepareTrafficPackTx(ctx, tx, input)
		if err != nil {
			return product, err
		}
		product.traffic, product.pkg, product.price.OriginalAmount = prepared, prepared.purchase.userPackage, prepared.Price()
	}
	product.price.PlanID = product.pkg.PlanID
	return product, nil
}

func (r *PackagePurchaseRepo) readPackOffer(ctx context.Context, c *ent.Client, kind order.Type, input EntitlementPurchase) (*ent.UserPackage, money.Amount, error) {
	pkg, err := readUserPackage(ctx, c, input.UserPackageID, input.UserID)
	if err != nil {
		return nil, money.Amount{}, err
	}
	if !packageTermContains(pkg, r.purchaseTime()) {
		return nil, money.Amount{}, packNotApplicable()
	}
	var price money.Amount
	var enabled bool
	var planIDs []uint64
	if kind == order.TypeUPGRADE_PACK {
		pack, err := upgradePackRow(ctx, c, input.PackID)
		if err != nil {
			return nil, price, err
		}
		price, enabled, planIDs = pack.Price, pack.Enabled, pack.PlanIds
	} else {
		pack, err := trafficPackRow(ctx, c, input.PackID)
		if err != nil {
			return nil, price, err
		}
		price, enabled, planIDs = pack.Price, pack.Enabled, pack.PlanIds
	}
	if !enabled || !biz.PackAppliesToPlan(pkg.PlanID, planIDs) {
		return nil, money.Amount{}, packNotApplicable()
	}
	return pkg, price, nil
}
