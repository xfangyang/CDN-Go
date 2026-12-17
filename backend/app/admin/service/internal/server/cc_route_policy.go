package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// ccRoutePolicies declares every CC 规则 route. / R-AUTH-06, §9.12
func ccRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/cc/matchers", Operation: admin.OperationCcServiceListMatchers, Permission: "cdn:cc:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/cc/matchers", Operation: admin.OperationCcServiceCreateMatcher, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/cc/matchers/{id}", Operation: admin.OperationCcServiceUpdateMatcher, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/cc/matchers/{id}/delete", Operation: admin.OperationCcServiceDeleteMatcher, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/cc/filters", Operation: admin.OperationCcServiceListFilters, Permission: "cdn:cc:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/cc/filters", Operation: admin.OperationCcServiceCreateFilter, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/cc/filters/{id}", Operation: admin.OperationCcServiceUpdateFilter, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/cc/filters/{id}/delete", Operation: admin.OperationCcServiceDeleteFilter, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/cc/rule-groups", Operation: admin.OperationCcServiceListRuleGroups, Permission: "cdn:cc:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/cc/rule-groups", Operation: admin.OperationCcServiceCreateRuleGroup, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/cc/rule-groups/{id}", Operation: admin.OperationCcServiceUpdateRuleGroup, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/cc/rule-groups/{id}/delete", Operation: admin.OperationCcServiceDeleteRuleGroup, Permission: "cdn:cc:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/cc/matchers", Operation: user.OperationMyCcServiceListMatchers, Permission: "cdn:my-cc:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/cc/matchers", Operation: user.OperationMyCcServiceCreateMatcher, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/cc/matchers/{id}", Operation: user.OperationMyCcServiceUpdateMatcher, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/cc/matchers/{id}/delete", Operation: user.OperationMyCcServiceDeleteMatcher, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/cc/filters", Operation: user.OperationMyCcServiceListFilters, Permission: "cdn:my-cc:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/cc/filters", Operation: user.OperationMyCcServiceCreateFilter, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/cc/filters/{id}", Operation: user.OperationMyCcServiceUpdateFilter, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/cc/filters/{id}/delete", Operation: user.OperationMyCcServiceDeleteFilter, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/cc/rule-groups", Operation: user.OperationMyCcServiceListRuleGroups, Permission: "cdn:my-cc:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/cc/rule-groups", Operation: user.OperationMyCcServiceCreateRuleGroup, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/cc/rule-groups/{id}", Operation: user.OperationMyCcServiceUpdateRuleGroup, Permission: "cdn:my-cc:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/cc/rule-groups/{id}/delete", Operation: user.OperationMyCcServiceDeleteRuleGroup, Permission: "cdn:my-cc:manage", Portal: u, License: write},
	}
}
