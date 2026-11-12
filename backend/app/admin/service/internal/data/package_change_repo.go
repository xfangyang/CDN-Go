package data

import (
	"context"
	"errors"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/packageplanassignment"
	appViewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const (
	PackageChangeModeNone    = "NONE"
	PackageChangeModePrimary = "PRIMARY"
	PackageChangeModeBackup  = "BACKUP"
)

// PackageChangeActor is derived from authenticated portal identity.
// CustomerID is zero for an admin and must equal OperatorID for a customer.
type PackageChangeActor struct {
	OperatorID uint32
	CustomerID uint32
}

type PackageChangeRequest struct {
	UserPackageID, TargetPlanID, Revision uint64
	Waive                                 bool
	Confirmation                          string
}

type PackageChangeCandidate struct {
	Plan      *ent.PackagePlan
	Mode      string
	Available bool
}

type PackageChangePreview struct {
	UserPackageID, TargetPlanID, Revision uint64
	targetRevision                        uint64
	Mode                                  string
	Quote                                 biz.PackageChangeQuote
	Violations                            []biz.PackageChangeViolation
	Confirmation                          string
}

type PackageChangeResult struct {
	Package *pb.AdminUserPackage
	Order   *pb.Order
	Term    *pb.UserPackageTerm
	Change  *ent.PackageChange
}

// PackageChangeResources must prove usage for the package's actual owner and
// reject inconsistent bindings. Its writers share the inventory fence.
// U-037/U-085：在同一事务内核验实际网站、转发及有效权益。
type PackageChangeResources interface {
	ReferenceTables() []string
	Usage(ctx context.Context, client *ent.Client, owner, packageID uint64) (biz.PackageChangeResourceUsage, error)
}

// PackageChangeSwitch stages M5-12's durable intent in the same transaction.
// R-PKG-20/U-087：切换执行器未接入时禁止发起需要切换的变更。
type PackageChangeSwitch interface {
	BeginTx(context.Context, *ent.Tx, *ent.PackageChange) error
}

type PackageChangeRepo struct {
	purchase  *PackagePurchaseRepo
	resources PackageChangeResources
	switcher  PackageChangeSwitch
}

func NewPackageChangeRepo(purchase *PackagePurchaseRepo, resources PackageChangeResources, switcher PackageChangeSwitch) *PackageChangeRepo {
	return &PackageChangeRepo{purchase: purchase, resources: resources, switcher: switcher}
}

func packageChangeInvalid() *kerrors.Error {
	return kerrors.BadRequest("PACKAGE_CHANGE_INVALID_REQUEST", "套餐变更参数无效")
}

func (a PackageChangeActor) kind() (string, error) {
	if a.OperatorID == 0 || (a.CustomerID != 0 && a.CustomerID != a.OperatorID) {
		return "", packageChangeInvalid()
	}
	if a.CustomerID != 0 {
		return appjwt.UserTypeCustomer, nil
	}
	return appjwt.UserTypeAdmin, nil
}

func validatePackageChangeRequest(a PackageChangeActor, req PackageChangeRequest, confirming bool) error {
	if !biz.ValidNodeID(req.UserPackageID) || !biz.ValidNodeID(req.TargetPlanID) ||
		((req.Revision != 0 || confirming) && !biz.ValidNodeID(req.Revision)) || (req.Waive && a.CustomerID != 0) {
		return packageChangeInvalid()
	}
	if confirming && req.Confirmation == "" {
		return kerrors.BadRequest("PACKAGE_CHANGE_INVALID_CONFIRMATION", "请先取得并确认变更报价")
	}
	return nil
}

func scopedChangePackage(ctx context.Context, client *ent.Client, actor PackageChangeActor, id uint64) (*ent.UserPackage, error) {
	kind, err := actor.kind()
	if err != nil {
		return nil, err
	}
	if err = financeActor(ctx, client, actor.OperatorID, kind); err != nil {
		return nil, err
	}
	return readUserPackage(ctx, client, id, actor.CustomerID)
}

// AuthorizeTx checks the authenticated actor and package ownership on both
// first use and replay. Eligibility and price are checked on fresh writes.
// 重放已提交结果仍须核验门户身份及套餐归属。
func (r *PackageChangeRepo) AuthorizeTx(ctx context.Context, tx *ent.Tx, actor PackageChangeActor, packageID uint64) error {
	_, err := scopedChangePackage(ctx, tx.Client(), actor, packageID)
	return err
}

func (r *PackageChangeRepo) read(ctx context.Context, fn func(context.Context, *ent.Client) error) (err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	store := r.purchase.nodes
	tx, err := store.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.Rollback()) }()
	client := tx.Client()
	if store.driver == "postgres" {
		if _, err = client.ExecContext(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY"); err != nil {
			return err
		}
	}
	return fn(ctx, client)
}

func packageChangeSource(ctx context.Context, client *ent.Client, pkg *ent.UserPackage, now time.Time) (biz.PackageChangeSource, error) {
	pending, err := client.PackageChange.Query().Where(packagechange.UserPackageIDEQ(pkg.ID),
		packagechange.StatusNEQ(packagechange.StatusCOMPLETED)).Exist(ctx)
	if err != nil {
		return biz.PackageChangeSource{}, err
	}
	source := biz.PackageChangeSource{
		PlanID: pkg.PlanID, RootDomainID: pkg.RootDomainID, ExpiresAt: pkg.ExpiresAt,
		Status:         pb.UserPackageStatus(pb.UserPackageStatus_value["USER_PACKAGE_STATUS_"+string(pkg.Status)]),
		DisableReasons: packageEffectiveReasons(pkg, now), ChangePending: pending,
	}
	return source, biz.ValidatePackageChangeSource(now, source)
}

func packageChangePrices(plan *ent.PackagePlan) biz.PackagePrices {
	return biz.PackagePrices{Month: plan.PriceMonth, Quarter: plan.PriceQuarter, Year: plan.PriceYear}
}

func backupLineValue(id *uint64) uint64 {
	if id == nil {
		return 0
	}
	return *id
}

func packageChangeLineMode(pkg *ent.UserPackage, plan *ent.PackagePlan) string {
	if pkg.LineGroupID != plan.LineGroupID {
		return PackageChangeModePrimary
	}
	newBackup := backupLineValue(plan.BackupLineGroupID)
	if newBackup != 0 && newBackup != backupLineValue(pkg.BackupLineGroupID) {
		return PackageChangeModeBackup
	}
	return PackageChangeModeNone
}

func (r *PackageChangeRepo) Candidates(ctx context.Context, actor PackageChangeActor, packageID uint64, offset, limit int) ([]PackageChangeCandidate, uint64, error) {
	if !validPackageChangePage(offset, limit) {
		return nil, 0, packageChangeInvalid()
	}
	var candidates []PackageChangeCandidate
	var total int
	err := r.read(ctx, func(ctx context.Context, client *ent.Client) error {
		pkg, err := scopedChangePackage(ctx, client, actor, packageID)
		if err != nil {
			return err
		}
		if _, err = packageChangeSource(ctx, client, pkg, r.purchase.purchaseTime()); err != nil {
			return err
		}
		query := client.PackagePlan.Query().Where(packageplan.RootDomainIDEQ(pkg.RootDomainID),
			packageplan.Or(packageplan.PriceMonthNotNil(), packageplan.PriceQuarterNotNil(), packageplan.PriceYearNotNil()),
			packageplan.IDNEQ(pkg.PlanID), packageplan.EnabledEQ(true), packageplan.Or(
				packageplan.SaleScopeEQ(packageplan.SaleScopePUBLIC),
				packageplan.And(packageplan.SaleScopeEQ(packageplan.SaleScopeASSIGNED),
					packageplan.HasAssignmentsWith(packageplanassignment.UserIDEQ(pkg.UserID))),
			))
		total, err = query.Clone().Count(ctx)
		if err != nil {
			return err
		}
		plans, err := query.Order(packageplan.BySort(), packageplan.ByID()).Offset(offset).Limit(limit).All(ctx)
		if err != nil {
			return err
		}
		for _, plan := range plans {
			mode := packageChangeLineMode(pkg, plan)
			candidates = append(candidates, PackageChangeCandidate{Plan: plan, Mode: mode, Available: mode == PackageChangeModeNone || r.switcher != nil})
		}
		return nil
	})
	return candidates, uint64(total), err
}

func (r *PackageChangeRepo) readResourceUsage(ctx context.Context, client *ent.Client, pkg *ent.UserPackage) (biz.PackageChangeResourceUsage, error) {
	var tables []string
	if r.resources != nil {
		tables = r.resources.ReferenceTables()
	}
	if err := checkUnknownPackageDeleteReferences(ctx, client, r.purchase.nodes.driver, tables); err != nil {
		return biz.PackageChangeResourceUsage{}, err
	}
	if r.resources == nil {
		return biz.PackageChangeResourceUsage{}, nil
	}
	return r.resources.Usage(ctx, client, pkg.UserID, pkg.ID)
}
