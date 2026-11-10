package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

func packageCatalogRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/package-groups", Operation: admin.OperationPackageGroupServiceList, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/package-groups/{id}", Operation: admin.OperationPackageGroupServiceGet, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/package-groups", Operation: admin.OperationPackageGroupServiceCreate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/package-groups/{id}", Operation: admin.OperationPackageGroupServiceUpdate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/package-groups/{id}", Operation: admin.OperationPackageGroupServiceDelete, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/package-plans", Operation: admin.OperationPackagePlanServiceList, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/package-plans/{id}", Operation: admin.OperationPackagePlanServiceGet, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/package-plans", Operation: admin.OperationPackagePlanServiceCreate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/package-plans/{id}", Operation: admin.OperationPackagePlanServiceUpdate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/package-plans/{id}/enable", Operation: admin.OperationPackagePlanServiceEnable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/package-plans/{id}/disable", Operation: admin.OperationPackagePlanServiceDisable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/package-plan-assignments", Operation: admin.OperationPackagePlanServiceListAssignments, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/package-plans/{id}/grant-assignment", Operation: admin.OperationPackagePlanServiceGrantAssignment, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/package-plans/{id}/revoke-assignment", Operation: admin.OperationPackagePlanServiceRevokeAssignment, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/user/v1/package-catalog", Operation: user.OperationPackageCatalogServiceList, Permission: "cdn:my-package-catalog:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/package-catalog/{id}", Operation: user.OperationPackageCatalogServiceGet, Permission: "cdn:my-package-catalog:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
	}
}
