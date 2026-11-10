package biz

import (
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// PackageCatalogError returns stable errors for the catalog and admin forms.
func PackageCatalogError(reason string) *kerrors.Error {
	switch reason {
	case "NOT_FOUND":
		return pb.ErrorPackageCatalogErrorReasonNotFound("套餐或分组不存在")
	case "CONFLICT_REVISION":
		return pb.ErrorPackageCatalogErrorReasonConflictRevision("记录已更新，请刷新后重试")
	case "GROUP_IN_USE":
		return pb.ErrorPackageCatalogErrorReasonGroupInUse("分组仍有套餐方案引用")
	case "CONFIRMATION_REQUIRED":
		return pb.ErrorPackageCatalogErrorReasonConfirmationRequired("请确认删除分组")
	case "INVALID_LINE":
		return pb.ErrorPackageCatalogErrorReasonInvalidLine("请选择所属区域已启用的线路")
	case "INVALID_AREA":
		return pb.ErrorPackageCatalogErrorReasonInvalidArea("请选择存在的套餐区域")
	case "INVALID_GROUP":
		return pb.ErrorPackageCatalogErrorReasonInvalidGroup("请选择存在的套餐分组")
	case "INVALID_ROOT":
		return pb.ErrorPackageCatalogErrorReasonInvalidRoot("请选择已启用的根域名和 DNS 账号")
	case "INVALID_PRICE":
		return pb.ErrorPackageCatalogErrorReasonInvalidPrice("价格须为可精确存储的非负十进制金额")
	case "INVALID_CUSTOMER":
		return pb.ErrorPackageCatalogErrorReasonInvalidCustomer("请选择终端用户")
	case "ASSIGNED_ONLY":
		return pb.ErrorPackageCatalogErrorReasonAssignedOnly("仅专属方案可以授予专属购买资格")
	default:
		return pb.ErrorPackageCatalogErrorReasonInvalidRequest("套餐参数无效")
	}
}

func PackageName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" || len(name) > 128 || strings.ContainsRune(name, 0) {
		return "", PackageCatalogError("INVALID_REQUEST")
	}
	return name, nil
}

type PackagePrices struct {
	Month, Quarter, Year *money.Amount
}

// ValidatePackagePlan checks the sale fields without performing a DNS effect (R-PKG-01, U-066).
func ValidatePackagePlan(plan *pb.PackagePlan) (PackagePrices, error) {
	if plan == nil {
		return PackagePrices{}, PackageCatalogError("INVALID_REQUEST")
	}
	if _, err := PackageName(plan.GetName()); err != nil {
		return PackagePrices{}, err
	}
	if !ValidNodeID(plan.GetGroupId()) || !ValidNodeID(plan.GetAreaId()) ||
		!ValidNodeID(plan.GetLineGroupId()) || !ValidNodeID(plan.GetRootDomainId()) ||
		(plan.GetBackupLineGroupId() != 0 && !ValidNodeID(plan.GetBackupLineGroupId())) ||
		plan.GetTrafficQuotaBytes() < 0 || plan.GetBandwidthLimitBps() < 0 ||
		strings.ContainsRune(plan.GetDescription(), 0) {
		return PackagePrices{}, PackageCatalogError("INVALID_REQUEST")
	}
	switch plan.GetSaleScope() {
	case pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC, pb.PackageSaleScope_PACKAGE_SALE_SCOPE_ASSIGNED:
	default:
		return PackagePrices{}, PackageCatalogError("INVALID_REQUEST")
	}
	var result PackagePrices
	for _, price := range []struct {
		value string
		dest  **money.Amount
	}{
		{plan.GetPriceMonth(), &result.Month},
		{plan.GetPriceQuarter(), &result.Quarter},
		{plan.GetPriceYear(), &result.Year},
	} {
		if price.value == "" {
			continue
		}
		amount, err := money.Parse(price.value)
		if err != nil {
			return PackagePrices{}, PackageCatalogError("INVALID_PRICE").WithCause(err)
		}
		if amount.Decimal().IsNegative() {
			return PackagePrices{}, PackageCatalogError("INVALID_PRICE")
		}
		*price.dest = &amount
	}
	return result, nil
}
