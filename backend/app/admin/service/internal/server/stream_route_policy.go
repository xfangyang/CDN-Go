package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// streamRoutePolicies declares every 四层转发 route. / R-AUTH-06, §9.15
func streamRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/streams", Operation: admin.OperationStreamServiceList, Permission: "cdn:stream:view", Portal: a, License: read},
		{Method: "GET", Path: "/api/admin/v1/streams/{id}", Operation: admin.OperationStreamServiceGet, Permission: "cdn:stream:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/streams", Operation: admin.OperationStreamServiceCreate, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/streams/{id}", Operation: admin.OperationStreamServiceUpdate, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/streams/batch-update", Operation: admin.OperationStreamServiceBatchUpdate, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/streams/{id}/enable", Operation: admin.OperationStreamServiceEnable, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/streams/{id}/disable", Operation: admin.OperationStreamServiceDisable, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/streams/{id}/delete", Operation: admin.OperationStreamServiceDelete, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/streams/batch", Operation: admin.OperationStreamServiceBatchCreate, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/stream-groups", Operation: admin.OperationStreamServiceListGroups, Permission: "cdn:stream:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/stream-groups", Operation: admin.OperationStreamServiceCreateGroup, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/stream-groups/{id}", Operation: admin.OperationStreamServiceUpdateGroup, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/stream-groups/{id}/delete", Operation: admin.OperationStreamServiceDeleteGroup, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/admin/v1/stream-defaults", Operation: admin.OperationStreamServiceGetDefaults, Permission: "cdn:stream:view", Portal: a, License: read},
		{Method: "PUT", Path: "/api/admin/v1/stream-defaults", Operation: admin.OperationStreamServiceUpdateDefaults, Permission: "cdn:stream:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/streams", Operation: user.OperationMyStreamServiceList, Permission: "cdn:my-stream:view", Portal: u, License: read},
		{Method: "GET", Path: "/api/user/v1/streams/{id}", Operation: user.OperationMyStreamServiceGet, Permission: "cdn:my-stream:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/streams", Operation: user.OperationMyStreamServiceCreate, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/streams/{id}", Operation: user.OperationMyStreamServiceUpdate, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/streams/batch-update", Operation: user.OperationMyStreamServiceBatchUpdate, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/streams/{id}/enable", Operation: user.OperationMyStreamServiceEnable, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/streams/{id}/disable", Operation: user.OperationMyStreamServiceDisable, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/streams/{id}/delete", Operation: user.OperationMyStreamServiceDelete, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/streams/batch", Operation: user.OperationMyStreamServiceBatchCreate, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/stream-groups", Operation: user.OperationMyStreamServiceListGroups, Permission: "cdn:my-stream:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/stream-groups", Operation: user.OperationMyStreamServiceCreateGroup, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/stream-groups/{id}", Operation: user.OperationMyStreamServiceUpdateGroup, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/stream-groups/{id}/delete", Operation: user.OperationMyStreamServiceDeleteGroup, Permission: "cdn:my-stream:manage", Portal: u, License: write},
		{Method: "GET", Path: "/api/user/v1/stream-defaults", Operation: user.OperationMyStreamServiceGetDefaults, Permission: "cdn:my-stream:view", Portal: u, License: read},
		{Method: "PUT", Path: "/api/user/v1/stream-defaults", Operation: user.OperationMyStreamServiceUpdateDefaults, Permission: "cdn:my-stream:manage", Portal: u, License: write},
	}
}
