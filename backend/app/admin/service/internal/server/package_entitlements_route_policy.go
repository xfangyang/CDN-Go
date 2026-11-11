package server

import (
	"net/http"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	"cdn-go/pkg/routepolicy"
)

func packageEntitlementsRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: http.MethodGet, Path: "/api/admin/v1/upgrade-packs", Operation: admin.OperationUpgradePackServiceList, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/upgrade-packs/{id}", Operation: admin.OperationUpgradePackServiceGet, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/upgrade-packs", Operation: admin.OperationUpgradePackServiceCreate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/upgrade-packs/{id}", Operation: admin.OperationUpgradePackServiceUpdate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/upgrade-packs/{id}/enable", Operation: admin.OperationUpgradePackServiceEnable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/upgrade-packs/{id}/disable", Operation: admin.OperationUpgradePackServiceDisable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/user-upgrade-packs", Operation: admin.OperationUpgradePackServiceListSold, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/traffic-packs", Operation: admin.OperationTrafficPackServiceList, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/traffic-packs/{id}", Operation: admin.OperationTrafficPackServiceGet, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/traffic-packs", Operation: admin.OperationTrafficPackServiceCreate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/traffic-packs/{id}", Operation: admin.OperationTrafficPackServiceUpdate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/traffic-packs/{id}/enable", Operation: admin.OperationTrafficPackServiceEnable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/traffic-packs/{id}/disable", Operation: admin.OperationTrafficPackServiceDisable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/user-traffic-packs", Operation: admin.OperationTrafficPackServiceListSold, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
	}
}
