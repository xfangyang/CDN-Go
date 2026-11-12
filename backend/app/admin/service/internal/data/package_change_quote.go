package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/packageplanassignment"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type preparedPackageChange struct {
	preview  PackageChangePreview
	plan     *ent.PackagePlan
	snapshot *pb.UserPackageSnapshot
	newFQDN  string
}

// PackageChangeQuoteChangedError carries a fresh preview to the service. Its
// Error string excludes the authenticated confirmation. / U-084。
type PackageChangeQuoteChangedError struct {
	Preview *PackageChangePreview
}

func (*PackageChangeQuoteChangedError) Error() string {
	return "套餐变更报价已更新，请重新确认"
}
func (e *PackageChangeQuoteChangedError) Unwrap() error {
	return kerrors.Conflict("PACKAGE_CHANGE_QUOTE_CHANGED", e.Error())
}

func packageChangeScope(actor PackageChangeActor, preview PackageChangePreview) biz.PackageChangeQuoteScope {
	return biz.PackageChangeQuoteScope{
		OperatorID: actor.OperatorID, UserPackageID: preview.UserPackageID,
		Revision: preview.Revision, TargetPlanID: preview.TargetPlanID, TargetRevision: preview.targetRevision,
	}
}

func (r *PackageChangeRepo) signPreview(actor PackageChangeActor, preview *PackageChangePreview) error {
	if len(preview.Violations) > 0 {
		return nil
	}
	confirmation, err := biz.IssuePackageChangeConfirmation(r.purchase.keys, packageChangeScope(actor, *preview), preview.Quote)
	if err != nil {
		return err
	}
	preview.Confirmation = confirmation
	return nil
}

func (r *PackageChangeRepo) Preview(ctx context.Context, actor PackageChangeActor, req PackageChangeRequest) (*PackageChangePreview, error) {
	if err := validatePackageChangeRequest(actor, req, false); err != nil {
		return nil, err
	}
	var preview *PackageChangePreview
	err := r.read(ctx, func(ctx context.Context, client *ent.Client) error {
		pkg, err := scopedChangePackage(ctx, client, actor, req.UserPackageID)
		if err != nil {
			return err
		}
		if req.Revision != 0 {
			if err = writableUserPackage(pkg, req.Revision); err != nil {
				return err
			}
		}
		prepared, err := r.prepare(ctx, client, pkg, req, r.purchase.purchaseTime())
		if err != nil {
			return err
		}
		preview = &prepared.preview
		return r.signPreview(actor, preview)
	})
	if err != nil {
		return nil, err
	}
	return preview, nil
}

func (r *PackageChangeRepo) prepare(ctx context.Context, client *ent.Client, pkg *ent.UserPackage, req PackageChangeRequest, now time.Time) (preparedPackageChange, error) {
	var prepared preparedPackageChange
	source, err := packageChangeSource(ctx, client, pkg, now)
	if err != nil {
		return prepared, err
	}
	if err = financeCustomerExists(ctx, client, pkg.UserID); err != nil {
		return prepared, err
	}
	plan, err := packagePlanRow(ctx, client, req.TargetPlanID)
	if err != nil {
		return prepared, err
	}
	assigned := false
	if plan.SaleScope == packageplan.SaleScopeASSIGNED {
		assigned, err = client.PackagePlanAssignment.Query().Where(packageplanassignment.PlanIDEQ(plan.ID),
			packageplanassignment.UserIDEQ(pkg.UserID)).Exist(ctx)
		if err != nil {
			return prepared, err
		}
	}
	target := biz.PackageChangeTarget{
		PlanID: plan.ID, RootDomainID: plan.RootDomainID, Enabled: plan.Enabled, Assigned: assigned,
		SaleScope: pb.PackageSaleScope(pb.PackageSaleScope_value["PACKAGE_SALE_SCOPE_"+string(plan.SaleScope)]),
	}
	if err = biz.ValidatePackageChangeTarget(source, target); err != nil {
		return prepared, err
	}
	mode := packageChangeLineMode(pkg, plan)
	if mode != PackageChangeModeNone && r.switcher == nil {
		return prepared, kerrors.Conflict("PACKAGE_CHANGE_SWITCH_UNAVAILABLE", "线路切换服务尚未就绪")
	}
	if !biz.PackageChangeHasPrice(packageChangePrices(plan)) {
		return prepared, kerrors.Conflict("PACKAGE_CHANGE_TARGET_UNPRICED", "目标套餐没有可用于变更的定价周期")
	}
	if _, err = soldPackageBaseSnapshot(pkg); err != nil {
		return prepared, err
	}
	catalog := &PackageRepo{nodes: r.purchase.nodes, lines: r.purchase.packages.lines}
	if err = catalog.checkPlanBindings(ctx, client, packagePlanDTO(plan), mode != PackageChangeModeNone); err != nil {
		return prepared, err
	}
	root, err := client.RootDomain.Get(ctx, plan.RootDomainID)
	if err != nil {
		return prepared, err
	}
	if root.Domain != pkg.RootDomain || root.DNSAccountID != pkg.DNSAccountID {
		return prepared, kerrors.Conflict("PACKAGE_CHANGE_TARGET_UNAVAILABLE", "目标套餐根域名绑定已变化")
	}
	newLine, err := client.LineGroup.Get(ctx, plan.LineGroupID)
	if err != nil {
		return prepared, err
	}
	newFQDN := newLine.ResolveLabel + "." + root.Domain
	if mode != PackageChangeModePrimary && pkg.LineFqdn != newFQDN {
		return prepared, kerrors.Conflict("PACKAGE_CHANGE_TARGET_UNAVAILABLE", "套餐主线路绑定已变化")
	}

	snapshot := packageSnapshot(plan)
	usage, err := r.readResourceUsage(ctx, client, pkg)
	if err != nil {
		return prepared, err
	}
	grants, err := readActiveUpgrades(ctx, client, pkg, now)
	if err != nil {
		return prepared, err
	}
	upgrades, err := biz.SumPackageUpgrades(grants)
	if err != nil {
		return prepared, err
	}
	violations, err := biz.PackageChangeSnapshotViolations(usage, snapshot, upgrades)
	if err != nil {
		return prepared, err
	}
	prepared = preparedPackageChange{
		preview: PackageChangePreview{
			UserPackageID: pkg.ID, TargetPlanID: plan.ID, Revision: pkg.Revision,
			targetRevision: plan.Revision, Mode: mode, Violations: violations,
			Quote: biz.PackageChangeQuote{Waived: req.Waive},
		},
		plan: plan, snapshot: snapshot, newFQDN: newFQDN,
	}
	if len(violations) > 0 {
		return prepared, nil
	}
	terms, err := loadPackageChangeTerms(ctx, client, pkg, now)
	if err != nil {
		return prepared, err
	}
	prepared.preview.Quote, err = biz.CalculatePackageChangeQuote(biz.PackageChangeQuoteInput{
		Now: now, ExpiresAt: pkg.ExpiresAt, Terms: terms, Prices: packageChangePrices(plan), Waive: req.Waive,
	})
	return prepared, err
}
