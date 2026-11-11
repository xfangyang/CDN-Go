package server

import (
	"net/http"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	"cdn-go/pkg/routepolicy"
)

func packageMarketingRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: http.MethodGet, Path: "/api/admin/v1/marketing-rules", Operation: admin.OperationMarketingRuleServiceList, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/marketing-rules/{id}", Operation: admin.OperationMarketingRuleServiceGet, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/marketing-rules", Operation: admin.OperationMarketingRuleServiceCreate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/marketing-rules/{id}", Operation: admin.OperationMarketingRuleServiceUpdate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/marketing-rules/{id}/enable", Operation: admin.OperationMarketingRuleServiceEnable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/marketing-rules/{id}/disable", Operation: admin.OperationMarketingRuleServiceDisable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/coupons", Operation: admin.OperationCouponServiceList, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/coupons/{id}", Operation: admin.OperationCouponServiceGet, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/coupons", Operation: admin.OperationCouponServiceCreate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/coupons/{id}", Operation: admin.OperationCouponServiceUpdate, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/coupons/{id}/enable", Operation: admin.OperationCouponServiceEnable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/coupons/{id}/disable", Operation: admin.OperationCouponServiceDisable, Permission: "cdn:package:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/coupon-usages", Operation: admin.OperationCouponServiceListUsages, Permission: "cdn:package:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
	}
}
