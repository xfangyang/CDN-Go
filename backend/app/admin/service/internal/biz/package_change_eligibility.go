package biz

import (
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type PackageChangeSource struct {
	PlanID         uint64
	RootDomainID   uint64
	Status         pb.UserPackageStatus
	DisableReasons []string
	ExpiresAt      time.Time
	ChangePending  bool
}

type PackageChangeTarget struct {
	PlanID       uint64
	RootDomainID uint64
	Enabled      bool
	SaleScope    pb.PackageSaleScope
	Assigned     bool
}

// ValidatePackageChangeSource checks the owned instance at the transaction's
// current time. Traffic exhaustion alone may be resolved by changing plans.
// R-PKG-16：仅流量超限停用的套餐仍可变更。
func ValidatePackageChangeSource(now time.Time, source PackageChangeSource) error {
	if now.IsZero() || source.ExpiresAt.IsZero() || !ValidNodeID(source.PlanID) || !ValidNodeID(source.RootDomainID) {
		return packageChangeInvalidRequest()
	}
	active := source.Status == pb.UserPackageStatus_USER_PACKAGE_STATUS_ACTIVE ||
		(source.Status == pb.UserPackageStatus_USER_PACKAGE_STATUS_DISABLED &&
			slices.Contains(source.DisableReasons, "TRAFFIC_EXHAUSTED"))
	if !active || !source.ExpiresAt.After(now) {
		return packageChangeSourceUnavailable()
	}
	for _, reason := range source.DisableReasons {
		if reason != "TRAFFIC_EXHAUSTED" {
			return packageChangeSourceUnavailable()
		}
	}
	if source.ChangePending {
		return kerrors.Conflict("PACKAGE_CHANGE_IN_PROGRESS", "该套餐有尚未完成的变更")
	}
	return nil
}

// ValidatePackageChangeTarget is shared by the target list, quote and confirm.
// R-PKG-16：按原套餐根域名和当前客户资格筛选目标。
func ValidatePackageChangeTarget(source PackageChangeSource, target PackageChangeTarget) error {
	if !ValidNodeID(source.PlanID) || !ValidNodeID(source.RootDomainID) ||
		!ValidNodeID(target.PlanID) || !ValidNodeID(target.RootDomainID) {
		return packageChangeInvalidRequest()
	}
	qualified := target.SaleScope == pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC ||
		(target.SaleScope == pb.PackageSaleScope_PACKAGE_SALE_SCOPE_ASSIGNED && target.Assigned)
	if !target.Enabled || !qualified || source.PlanID == target.PlanID || source.RootDomainID != target.RootDomainID {
		return kerrors.Conflict("PACKAGE_CHANGE_TARGET_UNAVAILABLE", "目标套餐不满足变更条件")
	}
	return nil
}

func packageChangeInvalidRequest() *kerrors.Error {
	return kerrors.BadRequest("PACKAGE_CHANGE_INVALID_REQUEST", "套餐变更参数无效")
}

func packageChangeSourceUnavailable() *kerrors.Error {
	return kerrors.Conflict("PACKAGE_CHANGE_SOURCE_UNAVAILABLE", "当前套餐状态不允许变更")
}
