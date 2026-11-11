package server

import (
	"net/http"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

func packagePurchaseWriteChecksLicenseInTransaction(operation string) bool {
	switch operation {
	case admin.OperationPackagePurchaseServiceAssign, admin.OperationPackagePurchaseServiceExtend,
		user.OperationMyPackagePurchaseServiceCheckout:
		return true
	default:
		return false
	}
}

func packagePurchaseRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: http.MethodPost, Path: "/api/admin/v1/user-packages/assign", Operation: admin.OperationPackagePurchaseServiceAssign, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/user-packages/{id}/extend", Operation: admin.OperationPackagePurchaseServiceExtend, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/user/v1/package-purchases/quote", Operation: user.OperationMyPackagePurchaseServiceQuote, Permission: "cdn:my-user-package:purchase", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/package-purchases/checkout", Operation: user.OperationMyPackagePurchaseServiceCheckout, Permission: "cdn:my-user-package:purchase", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
	}
}
