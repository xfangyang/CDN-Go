package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// banRoutePolicies declares every ban list route. / R-AUTH-06, M7-07
func banRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/bans", Operation: admin.OperationBanServiceList, Permission: "cdn:ban:view", Portal: a, License: read},
		{Method: "GET", Path: "/api/admin/v1/bans/stats", Operation: admin.OperationBanServiceStats, Permission: "cdn:ban:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/bans/unblock", Operation: admin.OperationBanServiceUnblock, Permission: "cdn:ban:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/bans", Operation: user.OperationMyBanServiceList, Permission: "cdn:my-ban:view", Portal: u, License: read},
		{Method: "GET", Path: "/api/user/v1/bans/stats", Operation: user.OperationMyBanServiceStats, Permission: "cdn:my-ban:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/bans/unblock", Operation: user.OperationMyBanServiceUnblock, Permission: "cdn:my-ban:manage", Portal: u, License: write},
	}
}
