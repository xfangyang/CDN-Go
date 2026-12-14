package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// cacheTaskRoutePolicies declares every purge/preload route. / R-AUTH-06
func cacheTaskRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/cache-tasks", Operation: admin.OperationCacheTaskServiceList, Permission: "cdn:cache-task:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/cache-tasks", Operation: admin.OperationCacheTaskServiceCreate, Permission: "cdn:cache-task:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/cache-tasks", Operation: user.OperationMyCacheTaskServiceList, Permission: "cdn:my-cache-task:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/cache-tasks", Operation: user.OperationMyCacheTaskServiceCreate, Permission: "cdn:my-cache-task:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/cache-tasks/quota", Operation: user.OperationMyCacheTaskServiceQuota, Permission: "cdn:my-cache-task:view", Portal: u, License: read},
	}
}
