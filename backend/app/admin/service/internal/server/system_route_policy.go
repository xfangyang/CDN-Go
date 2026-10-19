package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// systemRoutePolicies is reviewed independently of generated registrations. / 不从实际路由反向生成授权。
func systemRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/settings/sections/{section}", Operation: admin.OperationSettingServiceGetSection, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/settings/sections/{section}", Operation: admin.OperationSettingServiceUpdateSection, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/announcements", Operation: admin.OperationAnnouncementServiceList, Permission: "cdn:announcement:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/announcements/{id}", Operation: admin.OperationAnnouncementServiceGet, Permission: "cdn:announcement:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/announcements", Operation: admin.OperationAnnouncementServiceCreate, Permission: "cdn:announcement:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/announcements/{id}", Operation: admin.OperationAnnouncementServiceUpdate, Permission: "cdn:announcement:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/customer-messages", Operation: admin.OperationCustomerMessageServiceList, Permission: "cdn:message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/customer-messages/{id}", Operation: admin.OperationCustomerMessageServiceGet, Permission: "cdn:message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/notification-tasks", Operation: admin.OperationNotificationTaskServiceList, Permission: "cdn:notification:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/notification-tasks/{id}", Operation: admin.OperationNotificationTaskServiceGet, Permission: "cdn:notification:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/announcements", Operation: user.OperationAnnouncementServiceList, Permission: "cdn:my-announcement:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/announcements/{id}", Operation: user.OperationAnnouncementServiceGet, Permission: "cdn:my-announcement:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/messages", Operation: user.OperationCustomerMessageServiceList, Permission: "cdn:my-message:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/messages/{id}", Operation: user.OperationCustomerMessageServiceGet, Permission: "cdn:my-message:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/user/v1/messages/{id}/read", Operation: user.OperationCustomerMessageServiceMarkRead, Permission: "cdn:my-message:read", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/user/v1/messages/read-all", Operation: user.OperationCustomerMessageServiceMarkAllRead, Permission: "cdn:my-message:read", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/user/v1/me/subscriptions", Operation: user.OperationNotificationSubscriptionServiceList, Permission: "cdn:my-subscription:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/user/v1/me/subscriptions", Operation: user.OperationNotificationSubscriptionServiceUpdate, Permission: "cdn:my-subscription:manage", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
	}
}
