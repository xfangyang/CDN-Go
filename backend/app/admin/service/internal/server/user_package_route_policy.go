package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

func userPackageRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/user-packages", Operation: admin.OperationUserPackageServiceList, Permission: "cdn:user-package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/user-packages/{id}", Operation: admin.OperationUserPackageServiceGet, Permission: "cdn:user-package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/user-packages/{id}/enable", Operation: admin.OperationUserPackageServiceEnable, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/user-packages/{id}/disable", Operation: admin.OperationUserPackageServiceDisable, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/user-packages/{id}/sync", Operation: admin.OperationUserPackageServiceSync, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/user-packages/{id}/adjust-usage", Operation: admin.OperationUserPackageServiceAdjustUsage, Permission: "cdn:user-package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/user/v1/user-packages", Operation: user.OperationMyUserPackageServiceList, Permission: "cdn:my-user-package:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/user-packages/{id}", Operation: user.OperationMyUserPackageServiceGet, Permission: "cdn:my-user-package:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
	}
}
