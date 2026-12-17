package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// aclRoutePolicies declares every ACL route. / R-AUTH-06, §9.13
func aclRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/acls", Operation: admin.OperationAclServiceList, Permission: "cdn:acl:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/acls", Operation: admin.OperationAclServiceCreate, Permission: "cdn:acl:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/acls/{id}", Operation: admin.OperationAclServiceUpdate, Permission: "cdn:acl:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/acls/{id}/delete", Operation: admin.OperationAclServiceDelete, Permission: "cdn:acl:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/acls", Operation: user.OperationMyAclServiceList, Permission: "cdn:my-acl:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/acls", Operation: user.OperationMyAclServiceCreate, Permission: "cdn:my-acl:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/acls/{id}", Operation: user.OperationMyAclServiceUpdate, Permission: "cdn:my-acl:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/acls/{id}/delete", Operation: user.OperationMyAclServiceDelete, Permission: "cdn:my-acl:manage", Portal: u, License: write},
	}
}
