package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// siteRoutePolicies declares every website route. / R-AUTH-06
func siteRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/sites", Operation: admin.OperationSiteServiceList, Permission: "cdn:site:view", Portal: a, License: read},
		{Method: "GET", Path: "/api/admin/v1/sites/{id}", Operation: admin.OperationSiteServiceGet, Permission: "cdn:site:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/sites", Operation: admin.OperationSiteServiceCreate, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/sites/{id}", Operation: admin.OperationSiteServiceUpdate, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/sites/{id}/enable", Operation: admin.OperationSiteServiceEnable, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/sites/{id}/disable", Operation: admin.OperationSiteServiceDisable, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/sites/{id}/delete", Operation: admin.OperationSiteServiceDelete, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/sites", Operation: user.OperationMySiteServiceList, Permission: "cdn:my-site:view", Portal: u, License: read},
		{Method: "GET", Path: "/api/user/v1/sites/{id}", Operation: user.OperationMySiteServiceGet, Permission: "cdn:my-site:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/sites", Operation: user.OperationMySiteServiceCreate, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/sites/{id}", Operation: user.OperationMySiteServiceUpdate, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/sites/{id}/enable", Operation: user.OperationMySiteServiceEnable, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/sites/{id}/disable", Operation: user.OperationMySiteServiceDisable, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/sites/{id}/delete", Operation: user.OperationMySiteServiceDelete, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/admin/v1/sites/batch", Operation: admin.OperationSiteServiceBatchCreate, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/site-groups", Operation: admin.OperationSiteServiceListGroups, Permission: "cdn:site:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/site-groups", Operation: admin.OperationSiteServiceCreateGroup, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/site-groups/{id}", Operation: admin.OperationSiteServiceUpdateGroup, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/site-groups/{id}/delete", Operation: admin.OperationSiteServiceDeleteGroup, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/site-defaults", Operation: admin.OperationSiteServiceGetDefaults, Permission: "cdn:site:view", Portal: a, License: read},
		{Method: "PUT", Path: "/api/admin/v1/site-defaults", Operation: admin.OperationSiteServiceUpdateDefaults, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/site-defaults/delete", Operation: admin.OperationSiteServiceDeleteDefaults, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/site-defaults/resolve", Operation: admin.OperationSiteServiceResolveDefaults, Permission: "cdn:site:view", Portal: a, License: read},
		{Method: "GET", Path: "/api/user/v1/site-defaults", Operation: user.OperationMySiteServiceGetDefaults, Permission: "cdn:my-site:view", Portal: u, License: read},
		{Method: "PUT", Path: "/api/user/v1/site-defaults", Operation: user.OperationMySiteServiceUpdateDefaults, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/site-defaults/delete", Operation: user.OperationMySiteServiceDeleteDefaults, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/site-defaults/resolve", Operation: user.OperationMySiteServiceResolveDefaults, Permission: "cdn:my-site:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/admin/v1/sites/batch-update", Operation: admin.OperationSiteServiceBatchUpdate, Permission: "cdn:site:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/sites/{id}/dns-check", Operation: admin.OperationSiteServiceCheckDns, Permission: "cdn:site:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/user/v1/sites/batch-update", Operation: user.OperationMySiteServiceBatchUpdate, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/sites/{id}/dns-check", Operation: user.OperationMySiteServiceCheckDns, Permission: "cdn:my-site:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/sites/batch", Operation: user.OperationMySiteServiceBatchCreate, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/site-groups", Operation: user.OperationMySiteServiceListGroups, Permission: "cdn:my-site:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/site-groups", Operation: user.OperationMySiteServiceCreateGroup, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/site-groups/{id}", Operation: user.OperationMySiteServiceUpdateGroup, Permission: "cdn:my-site:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/site-groups/{id}/delete", Operation: user.OperationMySiteServiceDeleteGroup, Permission: "cdn:my-site:manage", Portal: u, License: write},
	}
}
