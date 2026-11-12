package server

import (
	"net/http"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

func packageChangeWriteChecksLicenseInTransaction(operation string) bool {
	return operation == admin.OperationPackageChangeServiceApply || operation == user.OperationMyPackageChangeServiceApply
}

func packageChangeRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: http.MethodGet, Path: "/api/admin/v1/user-packages/{id}/terms", Operation: admin.OperationPackageChangeServiceListTerms, Permission: "cdn:user-package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/user-packages/{id}/changes", Operation: admin.OperationPackageChangeServiceListChanges, Permission: "cdn:user-package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/user-packages/{id}/change-targets", Operation: admin.OperationPackageChangeServiceListTargets, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/user-packages/{id}/change-quote", Operation: admin.OperationPackageChangeServiceQuote, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/user-packages/{id}/change", Operation: admin.OperationPackageChangeServiceApply, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/user-packages/{id}/changes/{change_id}/retry", Operation: admin.OperationPackageChangeServiceRetry, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/user/v1/user-packages/{id}/terms", Operation: user.OperationMyPackageChangeServiceListTerms, Permission: "cdn:my-user-package:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/user/v1/user-packages/{id}/changes", Operation: user.OperationMyPackageChangeServiceListChanges, Permission: "cdn:my-user-package:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/user/v1/user-packages/{id}/change-targets", Operation: user.OperationMyPackageChangeServiceListTargets, Permission: "cdn:my-user-package:purchase", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/user-packages/{id}/change-quote", Operation: user.OperationMyPackageChangeServiceQuote, Permission: "cdn:my-user-package:purchase", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/user-packages/{id}/change", Operation: user.OperationMyPackageChangeServiceApply, Permission: "cdn:my-user-package:purchase", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
	}
}
