package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// wafRoutePolicies declares every WAF rule library route. / R-AUTH-06, §9.14
func wafRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/waf-libraries", Operation: admin.OperationWafServiceList, Permission: "cdn:waf:view", Portal: a, License: read},
		{Method: "GET", Path: "/api/admin/v1/waf-libraries/{id}", Operation: admin.OperationWafServiceGet, Permission: "cdn:waf:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/waf-libraries", Operation: admin.OperationWafServiceCreate, Permission: "cdn:waf:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/waf-libraries/{id}", Operation: admin.OperationWafServiceUpdate, Permission: "cdn:waf:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/waf-libraries/{id}/delete", Operation: admin.OperationWafServiceDelete, Permission: "cdn:waf:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/waf-libraries/{id}/sync", Operation: admin.OperationWafServiceSyncNow, Permission: "cdn:waf:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/waf-libraries", Operation: user.OperationMyWafServiceList, Permission: "cdn:my-waf:view", Portal: u, License: read},
		{Method: "GET", Path: "/api/user/v1/waf-libraries/{id}", Operation: user.OperationMyWafServiceGet, Permission: "cdn:my-waf:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/waf-libraries", Operation: user.OperationMyWafServiceCreate, Permission: "cdn:my-waf:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/waf-libraries/{id}", Operation: user.OperationMyWafServiceUpdate, Permission: "cdn:my-waf:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/waf-libraries/{id}/delete", Operation: user.OperationMyWafServiceDelete, Permission: "cdn:my-waf:manage", Portal: u, License: write},
	}
}
