package server

import (
	pb "cdn-go/api/gen/go/license/admin/service/v1"
	"cdn-go/pkg/routepolicy"
)

func sellerRoutes() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/license/admin/v1/auth/captcha", Operation: pb.OperationSellerAuthServiceCaptcha, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Public: true},
		{Method: "POST", Path: "/license/admin/v1/auth/login", Operation: pb.OperationSellerAuthServiceLogin, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "POST", Path: "/license/admin/v1/auth/verify", Operation: pb.OperationSellerAuthServiceVerify, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "GET", Path: "/license/admin/v1/auth/me", Operation: pb.OperationSellerAuthServiceMe, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_account:read"},
		{Method: "POST", Path: "/license/admin/v1/auth/logout", Operation: pb.OperationSellerAuthServiceLogout, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity, Permission: "cdn:license_account:session"},
		{Method: "GET", Path: "/license/admin/v1/customers", Operation: pb.OperationCustomerServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_customer:read"},
		{Method: "GET", Path: "/license/admin/v1/customers/{id}", Operation: pb.OperationCustomerServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_customer:read"},
		{Method: "POST", Path: "/license/admin/v1/customers", Operation: pb.OperationCustomerServiceCreate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_customer:create"},
		{Method: "GET", Path: "/license/admin/v1/templates", Operation: pb.OperationTemplateServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_template:read"},
		{Method: "GET", Path: "/license/admin/v1/templates/{id}", Operation: pb.OperationTemplateServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_template:read"},
		{Method: "POST", Path: "/license/admin/v1/templates", Operation: pb.OperationTemplateServiceCreate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_template:create"},
		{Method: "GET", Path: "/license/admin/v1/licenses", Operation: pb.OperationLicenseServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_license:read"},
		{Method: "GET", Path: "/license/admin/v1/licenses/{id}", Operation: pb.OperationLicenseServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_license:read"},
		{Method: "POST", Path: "/license/admin/v1/licenses", Operation: pb.OperationLicenseServiceCreate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:create"},
		{Method: "PUT", Path: "/license/admin/v1/customers/{id}", Operation: pb.OperationCustomerServiceUpdate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_customer:update"},
		{Method: "PUT", Path: "/license/admin/v1/templates/{id}", Operation: pb.OperationTemplateServiceUpdate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_template:update"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/extend", Operation: pb.OperationLicenseServiceExtend, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:extend"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/suspend", Operation: pb.OperationLicenseServiceSuspend, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:suspend"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/resume", Operation: pb.OperationLicenseServiceResume, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:resume"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/revoke", Operation: pb.OperationLicenseServiceRevoke, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:revoke"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/node-limit", Operation: pb.OperationLicenseServiceSetNodeLimit, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:node_limit"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/unbind", Operation: pb.OperationLicenseServiceUnbind, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:unbind"},
		{Method: "POST", Path: "/license/admin/v1/licenses/{id}/activation-code", Operation: pb.OperationLicenseServiceIssueActivationCode, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_license:activation_code"},
		{Method: "GET", Path: "/license/admin/v1/check-events", Operation: pb.OperationCheckEventServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_check_event:read"},
		{Method: "GET", Path: "/license/admin/v1/change-logs", Operation: pb.OperationChangeLogServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_change_log:read"},
		{Method: "GET", Path: "/license/admin/v1/overview", Operation: pb.OperationOverviewServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_overview:read"},
		{Method: "GET", Path: "/license/admin/v1/permissions", Operation: pb.OperationPermissionServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_permission:read"},
		{Method: "GET", Path: "/license/admin/v1/roles", Operation: pb.OperationPermissionServiceListRoles, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_permission:read"},
		{Method: "POST", Path: "/license/admin/v1/roles", Operation: pb.OperationPermissionServiceCreateRole, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_permission:manage"},
		{Method: "PUT", Path: "/license/admin/v1/roles/{id}", Operation: pb.OperationPermissionServiceUpdateRole, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_permission:manage"},
		{Method: "GET", Path: "/license/admin/v1/accounts", Operation: pb.OperationPermissionServiceListAccounts, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_permission:manage"},
		{Method: "POST", Path: "/license/admin/v1/accounts", Operation: pb.OperationPermissionServiceCreateAccount, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_permission:manage"},
		{Method: "PUT", Path: "/license/admin/v1/accounts/{id}", Operation: pb.OperationPermissionServiceUpdateAccount, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_permission:manage"},
		{Method: "POST", Path: "/license/admin/v1/apis/sync", Operation: pb.OperationPermissionServiceSyncApis, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_permission:manage"},
		{Method: "POST", Path: "/license/admin/v1/menus/sync", Operation: pb.OperationPermissionServiceSyncMenus, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_permission:manage"},
		{Method: "GET", Path: "/license/admin/v1/menus", Operation: pb.OperationMenuServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_account:read"},
	}
}

// Partial composition is used by isolated seller-service tests; deployments include the store by default.
// 独立销售方装配可省略商店，正式服务默认包含全部门户。
func FullRouteRegistry(includeStore ...bool) (*routepolicy.Registry, error) {
	enabled := true
	if len(includeStore) > 0 {
		enabled = includeStore[0]
	}
	return newRouteRegistry(true, true, enabled)
}
