package server

import (
	"net/http"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	cdnAdminV1 "cdn-go/api/gen/go/cdn/admin/service/v1"
	cdnUserV1 "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/routepolicy"
)

// OperationSSESubscribe 是 SSE 传输层操作标识；授权使用既有 sys:access_backend。 / Identify subscriptions while retaining the existing backend-access permission.
const OperationSSESubscribe = "/admin.service.v1.InternalMessageService/Subscribe"

const OperationSSEPreflight = "/admin.service.v1.InternalMessageService/SubscribePreflight"

// NewRouteRegistry 返回显式审核的门户路由声明。空 SSE 路径表示该监听器未启用。 / Build reviewed portal policies, omitting SSE when disabled.
func NewRouteRegistry(ssePath string) (*routepolicy.Registry, error) {
	routes := append(adminRoutePolicies(), webRoutePolicies()...)
	routes = append(routes, accountRoutePolicies()...)
	routes = append(routes, packageCatalogRoutePolicies()...)
	routes = append(routes, packageEntitlementsRoutePolicies()...)
	routes = append(routes, packageMarketingRoutePolicies()...)
	routes = append(routes, userPackageRoutePolicies()...)
	routes = append(routes, siteRoutePolicies()...)
	routes = append(routes, streamRoutePolicies()...)
	routes = append(routes, ccRoutePolicies()...)
	routes = append(routes, aclRoutePolicies()...)
	routes = append(routes, wafRoutePolicies()...)
	routes = append(routes, certificateRoutePolicies()...)
	routes = append(routes, cacheTaskRoutePolicies()...)
	routes = append(routes, banRoutePolicies()...)
	routes = append(routes, packagePurchaseRoutePolicies()...)
	routes = append(routes, packageChangeRoutePolicies()...)
	routes = append(routes, financeRoutePolicies()...)
	routes = append(routes, systemRoutePolicies()...)
	if ssePath != "" {
		routes = append(routes, routepolicy.Route{
			Method: http.MethodGet, Path: ssePath, Operation: OperationSSESubscribe,
			Permission: constants.SystemAccessBackendPermissionCode, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead,
		}, routepolicy.Route{
			Method: http.MethodOptions, Path: ssePath, Operation: OperationSSEPreflight,
			Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead,
		})
	}
	return routepolicy.New(routes)
}

func accountRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/l2-configs", Operation: cdnAdminV1.OperationL2ConfigServiceList, Permission: "cdn:l2:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/l2-configs/{id}", Operation: cdnAdminV1.OperationL2ConfigServiceGet, Permission: "cdn:l2:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/l2-configs/{id}/configuration", Operation: cdnAdminV1.OperationL2ConfigServiceConfiguration, Permission: "cdn:l2:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/l2-configs", Operation: cdnAdminV1.OperationL2ConfigServiceCreate, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/l2-configs/{id}", Operation: cdnAdminV1.OperationL2ConfigServiceUpdate, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/l2-configs/{id}", Operation: cdnAdminV1.OperationL2ConfigServiceDelete, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/l2-configs/{id}/members", Operation: cdnAdminV1.OperationL2ConfigServiceSaveMembers, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/l2-conditions", Operation: cdnAdminV1.OperationL2ConditionServiceList, Permission: "cdn:l2:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/l2-conditions/{id}", Operation: cdnAdminV1.OperationL2ConditionServiceGet, Permission: "cdn:l2:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/l2-conditions", Operation: cdnAdminV1.OperationL2ConditionServiceCreate, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/l2-conditions/{id}", Operation: cdnAdminV1.OperationL2ConditionServiceUpdate, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/l2-conditions/{id}", Operation: cdnAdminV1.OperationL2ConditionServiceDelete, Permission: "cdn:l2:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/monitor-points", Operation: cdnAdminV1.OperationMonitorPointServiceList, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-points/{id}", Operation: cdnAdminV1.OperationMonitorPointServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/monitor-points", Operation: cdnAdminV1.OperationMonitorPointServiceCreate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/monitor-points/{id}", Operation: cdnAdminV1.OperationMonitorPointServiceUpdate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/monitor-points/{id}", Operation: cdnAdminV1.OperationMonitorPointServiceDelete, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/monitor-points/{id}/installation", Operation: cdnAdminV1.OperationMonitorPointServiceInstallation, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/monitor-points/{id}/installation", Operation: cdnAdminV1.OperationMonitorPointServicePreviewInstallation, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-groups", Operation: cdnAdminV1.OperationMonitorGroupServiceList, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-groups/{id}", Operation: cdnAdminV1.OperationMonitorGroupServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/monitor-groups", Operation: cdnAdminV1.OperationMonitorGroupServiceCreate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/monitor-groups/{id}", Operation: cdnAdminV1.OperationMonitorGroupServiceUpdate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/monitor-groups/{id}", Operation: cdnAdminV1.OperationMonitorGroupServiceDelete, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/monitor-policies", Operation: cdnAdminV1.OperationMonitorPolicyServiceList, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-policies/{id}", Operation: cdnAdminV1.OperationMonitorPolicyServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/monitor-policies", Operation: cdnAdminV1.OperationMonitorPolicyServiceCreate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/monitor-policies/{id}", Operation: cdnAdminV1.OperationMonitorPolicyServiceUpdate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/monitor-policies/{id}", Operation: cdnAdminV1.OperationMonitorPolicyServiceDelete, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/monitor-targets", Operation: cdnAdminV1.OperationMonitorTargetServiceList, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-targets/{id}", Operation: cdnAdminV1.OperationMonitorTargetServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-switch-logs", Operation: cdnAdminV1.OperationMonitorSwitchLogServiceList, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-switch-logs/{id}", Operation: cdnAdminV1.OperationMonitorSwitchLogServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/monitor-settings", Operation: cdnAdminV1.OperationMonitorSettingsServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/monitor-settings", Operation: cdnAdminV1.OperationMonitorSettingsServiceUpdate, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/monitor-bandwidth/{node_id}", Operation: cdnAdminV1.OperationMonitorBandwidthServiceGet, Permission: "cdn:monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/monitor-bandwidth/{node_id}", Operation: cdnAdminV1.OperationMonitorBandwidthServiceUpdate, Permission: "cdn:monitor:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/overview", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetOverview, Permission: "cdn:overview:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/overview/network", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetNetwork, Permission: "cdn:overview:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/overview/top", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetTop, Permission: "cdn:overview:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/overview/summary", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetSummary, Permission: "cdn:overview:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/overview/operations", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetOperations, Permission: "cdn:overview:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/statistics/traffic", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetTrafficSeries, Permission: "cdn:statistics:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/statistics/ranking", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetSiteRanking, Permission: "cdn:statistics:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/statistics/ports", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetPortSeries, Permission: "cdn:statistics:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/statistics/port-ranking", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetPortRanking, Permission: "cdn:statistics:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/site-logs", Operation: cdnAdminV1.OperationCdnAdminPortalServiceListLogs, Permission: "cdn:access-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/site-logs/waf-summary", Operation: cdnAdminV1.OperationCdnAdminPortalServiceGetWafSummary, Permission: "cdn:access-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/log-downloads", Operation: cdnAdminV1.OperationCdnAdminPortalServiceListLogDownloads, Permission: "cdn:access-log:download", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/log-downloads", Operation: cdnAdminV1.OperationCdnAdminPortalServiceCreateLogDownload, Permission: "cdn:access-log:download", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/log-downloads/{id}/content", Operation: cdnAdminV1.OperationCdnAdminPortalServiceReadLogDownload, Permission: "cdn:access-log:download", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/overview", Operation: cdnUserV1.OperationUserPortalServiceGetOverview, Permission: "cdn:portal:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/overview/network", Operation: cdnUserV1.OperationUserPortalServiceGetNetwork, Permission: "cdn:portal:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/overview/top", Operation: cdnUserV1.OperationUserPortalServiceGetTop, Permission: "cdn:portal:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/overview/summary", Operation: cdnUserV1.OperationUserPortalServiceGetSummary, Permission: "cdn:portal:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/statistics/traffic", Operation: cdnUserV1.OperationUserPortalServiceGetTrafficSeries, Permission: "cdn:my-statistics:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/statistics/ranking", Operation: cdnUserV1.OperationUserPortalServiceGetSiteRanking, Permission: "cdn:my-statistics:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/statistics/ports", Operation: cdnUserV1.OperationUserPortalServiceGetPortSeries, Permission: "cdn:my-statistics:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/statistics/port-ranking", Operation: cdnUserV1.OperationUserPortalServiceGetPortRanking, Permission: "cdn:my-statistics:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/site-logs", Operation: cdnUserV1.OperationUserPortalServiceListLogs, Permission: "cdn:my-access-log:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/site-logs/waf-summary", Operation: cdnUserV1.OperationUserPortalServiceGetWafSummary, Permission: "cdn:my-access-log:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/log-downloads", Operation: cdnUserV1.OperationUserPortalServiceListLogDownloads, Permission: "cdn:my-access-log:download", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/user/v1/log-downloads", Operation: cdnUserV1.OperationUserPortalServiceCreateLogDownload, Permission: "cdn:my-access-log:download", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/user/v1/log-downloads/{id}/content", Operation: cdnUserV1.OperationUserPortalServiceReadLogDownload, Permission: "cdn:my-access-log:download", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/portal/navigation", Operation: cdnUserV1.OperationUserPortalServiceGetNavigation, Permission: "cdn:portal:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/license-runtime", Operation: cdnAdminV1.OperationMasterLicenseServiceGet, Permission: "cdn:license:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/license-runtime/activate", Operation: cdnAdminV1.OperationMasterLicenseServiceActivate, Permission: "cdn:license:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRecovery},
		{Method: "POST", Path: "/api/admin/v1/license-runtime/check", Operation: cdnAdminV1.OperationMasterLicenseServiceCheck, Permission: "cdn:license:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRecovery},
		{Method: "GET", Path: "/api/user/v1/license-mode", Operation: cdnUserV1.OperationLicenseModeServiceMode, Permission: "cdn:account:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/system-tasks", Operation: cdnAdminV1.OperationCdnSystemTaskServiceList, Permission: "cdn:task:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/system-tasks/{id}", Operation: cdnAdminV1.OperationCdnSystemTaskServiceGet, Permission: "cdn:task:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/system-tasks/{id}/cancel", Operation: cdnAdminV1.OperationCdnSystemTaskServiceCancel, Permission: "cdn:task:cancel", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/user/v1/logs/login", Operation: cdnUserV1.OperationAccountLogServiceListLogins, Permission: "cdn:my-log:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/logs/operations", Operation: cdnUserV1.OperationAccountLogServiceListOperations, Permission: "cdn:my-log:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/logs/login/{id}", Operation: cdnUserV1.OperationAccountLogServiceGetLogin, Permission: "cdn:my-log:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/logs/operations/{id}", Operation: cdnUserV1.OperationAccountLogServiceGetOperation, Permission: "cdn:my-log:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/initial-password", Operation: cdnAdminV1.OperationAccountSecurityServiceCompleteInitialPassword, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: "GET", Path: "/api/admin/v1/customers", Operation: cdnAdminV1.OperationCustomerServiceList, Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/customers/{id}", Operation: cdnAdminV1.OperationCustomerServiceGet, Permission: "cdn:customer:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/customers", Operation: cdnAdminV1.OperationCustomerServiceCreate, Permission: "cdn:customer:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/customers/{id}", Operation: cdnAdminV1.OperationCustomerServiceUpdate, Permission: "cdn:customer:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/line-groups", Operation: cdnAdminV1.OperationLineGroupServiceList, Permission: "cdn:line:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/line-groups/{id}", Operation: cdnAdminV1.OperationLineGroupServiceGet, Permission: "cdn:line:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/line-groups/{id}/configuration", Operation: cdnAdminV1.OperationLineGroupServiceConfiguration, Permission: "cdn:line:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/line-groups", Operation: cdnAdminV1.OperationLineGroupServiceCreate, Permission: "cdn:line:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/line-groups/{id}", Operation: cdnAdminV1.OperationLineGroupServiceUpdate, Permission: "cdn:line:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/line-groups/{id}", Operation: cdnAdminV1.OperationLineGroupServiceDelete, Permission: "cdn:line:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/line-groups/{id}/members", Operation: cdnAdminV1.OperationLineGroupServiceSaveMembers, Permission: "cdn:line:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/dns-accounts", Operation: cdnAdminV1.OperationDNSAccountServiceList, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/dns-accounts/{id}", Operation: cdnAdminV1.OperationDNSAccountServiceGet, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/dns-accounts", Operation: cdnAdminV1.OperationDNSAccountServiceCreate, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/dns-accounts/{id}", Operation: cdnAdminV1.OperationDNSAccountServiceUpdate, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/dns-accounts/{id}", Operation: cdnAdminV1.OperationDNSAccountServiceDelete, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/root-domains", Operation: cdnAdminV1.OperationRootDomainServiceList, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/root-domains/{id}", Operation: cdnAdminV1.OperationRootDomainServiceGet, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/root-domains", Operation: cdnAdminV1.OperationRootDomainServiceCreate, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/root-domains/{id}", Operation: cdnAdminV1.OperationRootDomainServiceUpdate, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/root-domains/{id}", Operation: cdnAdminV1.OperationRootDomainServiceDelete, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/dns-accounts/{id}/test-connection", Operation: cdnAdminV1.OperationDNSAccountServiceTestConnection, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/dns-reconcile", Operation: cdnAdminV1.OperationDNSReconcileServiceList, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/dns-reconcile/actions", Operation: cdnAdminV1.OperationDNSReconcileServiceApply, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/dns-errors", Operation: cdnAdminV1.OperationDNSReconcileServiceErrors, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/dns-errors/{id}/retry", Operation: cdnAdminV1.OperationDNSReconcileServiceRetry, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/dns-records", Operation: cdnAdminV1.OperationDNSRecordServiceList, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/dns-records/{id}", Operation: cdnAdminV1.OperationDNSRecordServiceGet, Permission: "cdn:dns:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/dns-records/{id}/ownership/preview", Operation: cdnAdminV1.OperationDNSRecordServicePreviewOwnership, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/dns-records/{id}/ownership/confirm", Operation: cdnAdminV1.OperationDNSRecordServiceConfirmOwnership, Permission: "cdn:dns:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/areas", Operation: cdnAdminV1.OperationAreaServiceList, Permission: "cdn:area:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/areas/{id}", Operation: cdnAdminV1.OperationAreaServiceGet, Permission: "cdn:area:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/areas", Operation: cdnAdminV1.OperationAreaServiceCreate, Permission: "cdn:area:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/areas/{id}", Operation: cdnAdminV1.OperationAreaServiceUpdate, Permission: "cdn:area:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/areas/{id}", Operation: cdnAdminV1.OperationAreaServiceDelete, Permission: "cdn:area:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/nodes/{id}/actions", Operation: cdnAdminV1.OperationNodeServiceAction, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/node-upgrades", Operation: cdnAdminV1.OperationNodeUpgradeServiceCreate, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/node-upgrades", Operation: cdnAdminV1.OperationNodeUpgradeServiceList, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/node-upgrades/{id}", Operation: cdnAdminV1.OperationNodeUpgradeServiceGet, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/nodes/{node_id}/operation", Operation: cdnAdminV1.OperationNodeServiceGetOperation, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/nodes/{node_id}/operation/{operation_id}/resume", Operation: cdnAdminV1.OperationNodeServiceResume, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/node-monitor", Operation: cdnAdminV1.OperationNodeMonitorServiceList, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/node-monitor/{node_id}/metrics", Operation: cdnAdminV1.OperationNodeMonitorServiceMetrics, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/nodes", Operation: cdnAdminV1.OperationNodeServiceList, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/nodes/{id}", Operation: cdnAdminV1.OperationNodeServiceGet, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/nodes/{id}", Operation: cdnAdminV1.OperationNodeServiceUpdate, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/scoped-settings/{category}/{scope}/{scope_id}", Operation: cdnAdminV1.OperationScopedSettingServiceGet, Permission: "cdn:config:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/scoped-settings/{category}/{scope}/{scope_id}", Operation: cdnAdminV1.OperationScopedSettingServiceUpdate, Permission: "cdn:config:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/nodes/{node_id}/publication", Operation: cdnAdminV1.OperationConfigPublishServiceGet, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/nodes/{node_id}/publication/retry", Operation: cdnAdminV1.OperationConfigPublishServiceRetry, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/nodes/{node_id}/ips", Operation: cdnAdminV1.OperationNodeServiceAddIPs, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/nodes/{node_id}/ips/{id}", Operation: cdnAdminV1.OperationNodeServiceUpdateIP, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/nodes/{node_id}/ips/{id}", Operation: cdnAdminV1.OperationNodeServiceDeleteIP, Permission: "cdn:node:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/install-tokens", Operation: cdnAdminV1.OperationInstallTokenServiceList, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/install-tokens/{id}", Operation: cdnAdminV1.OperationInstallTokenServiceGet, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/install-tokens", Operation: cdnAdminV1.OperationInstallTokenServiceIssue, Permission: "cdn:node:install", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/node-releases", Operation: cdnAdminV1.OperationInstallTokenServiceReleases, Permission: "cdn:node:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/user-groups", Operation: cdnAdminV1.OperationUserGroupServiceList, Permission: "cdn:user-group:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/user-groups/{id}", Operation: cdnAdminV1.OperationUserGroupServiceGet, Permission: "cdn:user-group:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/admin/v1/user-groups", Operation: cdnAdminV1.OperationUserGroupServiceCreate, Permission: "cdn:user-group:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "PUT", Path: "/api/admin/v1/user-groups/{id}", Operation: cdnAdminV1.OperationUserGroupServiceUpdate, Permission: "cdn:user-group:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "DELETE", Path: "/api/admin/v1/user-groups/{id}", Operation: cdnAdminV1.OperationUserGroupServiceDelete, Permission: "cdn:user-group:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/user-groups/{id}/default", Operation: cdnAdminV1.OperationUserGroupServiceSetDefault, Permission: "cdn:user-group:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/settings/registration", Operation: cdnAdminV1.OperationSettingServiceGetRegistration, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/settings/registration", Operation: cdnAdminV1.OperationSettingServiceUpdateRegistration, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/admin/v1/settings/mail", Operation: cdnAdminV1.OperationSettingServiceGetMail, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "PUT", Path: "/api/admin/v1/settings/mail", Operation: cdnAdminV1.OperationSettingServiceUpdateMail, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/admin/v1/settings/mail/test", Operation: cdnAdminV1.OperationSettingServiceTestMail, Permission: "cdn:settings:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: "GET", Path: "/api/user/v1/branding", Operation: cdnUserV1.OperationBrandingServiceGetBranding, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/admin/v1/branding", Operation: cdnAdminV1.OperationBrandingServiceGetBranding, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/api/user/v1/registration", Operation: cdnUserV1.OperationRegistrationServiceConfiguration, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/user/v1/registration/code", Operation: cdnUserV1.OperationRegistrationServiceSendRegistrationCode, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/user/v1/register", Operation: cdnUserV1.OperationRegistrationServiceRegister, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/user/v1/forgot-password", Operation: cdnUserV1.OperationRegistrationServiceForgotPassword, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: "POST", Path: "/api/user/v1/reset-password", Operation: cdnUserV1.OperationRegistrationServiceResetPassword, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: "GET", Path: "/api/user/v1/me/profile", Operation: cdnUserV1.OperationRegistrationServiceProfile, Permission: "cdn:account:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/api/user/v1/me/email/code", Operation: cdnUserV1.OperationRegistrationServiceSendBindingCode, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/api/user/v1/me/email", Operation: cdnUserV1.OperationRegistrationServiceBindEmail, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/user/v1/login", Operation: cdnUserV1.OperationUserAuthServiceLogin, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/user/v1/refresh-token", Operation: cdnUserV1.OperationUserAuthServiceRefreshToken, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodGet, Path: "/api/user/v1/captcha", Operation: cdnUserV1.OperationUserAuthServiceCaptcha, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/mfa/verify", Operation: cdnUserV1.OperationUserAuthServiceVerifyMfa, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/user/v1/initial-password", Operation: cdnUserV1.OperationUserAuthServiceCompleteInitialPassword, Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/user/v1/logout", Operation: cdnUserV1.OperationUserAuthServiceLogout, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodGet, Path: "/api/user/v1/me", Operation: cdnUserV1.OperationUserAccountServiceMe, Permission: "cdn:account:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/me/password", Operation: cdnUserV1.OperationUserAccountServiceChangePassword, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodGet, Path: "/api/user/v1/mfa/status", Operation: cdnUserV1.OperationUserAccountServiceMfaStatus, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/mfa/enroll/start", Operation: cdnUserV1.OperationUserAccountServiceStartEnroll, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/user/v1/mfa/enroll/confirm", Operation: cdnUserV1.OperationUserAccountServiceConfirmEnroll, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/user/v1/mfa/disable", Operation: cdnUserV1.OperationUserAccountServiceDisableMfa, Permission: "cdn:account:security", Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity},
	}
}

// 静态入口不执行登录，但仍显式登记门户以接受完整性检查。 / Static entry points are public and explicitly assigned to their portals.
func webRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: http.MethodGet, Path: "/admin", Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodHead, Path: "/admin", Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/admin/{web_path:.*}", Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodHead, Path: "/admin/{web_path:.*}", Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/{web_path:.*}", Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodHead, Path: "/{web_path:.*}", Public: true, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
	}
}

// adminRoutePolicies 是人工维护的固定声明，不从 proto、OpenAPI 或实际路由自动补齐。 / Maintain explicit policies independently of generated or registered routes.
// GoWind 保留接口的权限值沿用 ConvertCodeByPath；新增路由必须单独声明才能通过门禁。
func adminRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		// AuthenticationService
		{Method: http.MethodPost, Path: "/api/admin/v1/login", Operation: adminV1.OperationAuthenticationServiceLogin, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/logout", Operation: adminV1.OperationAuthenticationServiceLogout, Permission: "logout:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/forgot-password", Operation: adminV1.OperationAuthenticationServiceForgotPassword, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/reset-password-by-code", Operation: adminV1.OperationAuthenticationServiceResetPasswordByCode, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/refresh-token", Operation: adminV1.OperationAuthenticationServiceRefreshToken, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodGet, Path: "/api/admin/v1/captcha", Operation: adminV1.OperationAuthenticationServiceGenerateCaptcha, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/captcha/verify", Operation: adminV1.OperationAuthenticationServiceVerifyCaptcha, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		// MfaService
		{Method: http.MethodGet, Path: "/api/admin/v1/mfa/status", Operation: adminV1.OperationMfaServiceGetMFAStatus, Permission: "mfa:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/mfa/methods", Operation: adminV1.OperationMfaServiceListEnrolledMethods, Permission: "mfa:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/mfa/enroll/start", Operation: adminV1.OperationMfaServiceStartEnrollMethod, Permission: "mfa:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/mfa/enroll/confirm", Operation: adminV1.OperationMfaServiceConfirmEnrollMethod, Permission: "mfa:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/mfa/disable", Operation: adminV1.OperationMfaServiceDisableMFA, Permission: "mfa:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodDelete, Path: "/api/admin/v1/mfa/{credential_id}", Operation: adminV1.OperationMfaServiceRevokeMFADevice, Permission: "mfa:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/mfa/verify", Operation: adminV1.OperationMfaServiceVerifyMFAChallenge, Public: true, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		// UserProfileService
		{Method: http.MethodGet, Path: "/api/admin/v1/me", Operation: adminV1.OperationUserProfileServiceGetUser, Permission: "me:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPut, Path: "/api/admin/v1/me", Operation: adminV1.OperationUserProfileServiceUpdateUser, Permission: "me:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/me/password", Operation: adminV1.OperationUserProfileServiceChangePassword, Permission: "me:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodPost, Path: "/api/admin/v1/me/avatar", Operation: adminV1.OperationUserProfileServiceUploadAvatar, Permission: "me:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/me/avatar", Operation: adminV1.OperationUserProfileServiceDeleteAvatar, Permission: "me:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/me/contact", Operation: adminV1.OperationUserProfileServiceBindContact, Permission: "me:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/me/contact/verify", Operation: adminV1.OperationUserProfileServiceVerifyContact, Permission: "me:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// AdminPortalService
		{Method: http.MethodGet, Path: "/api/admin/v1/routes", Operation: adminV1.OperationAdminPortalServiceGetNavigation, Permission: "route:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/perm-codes", Operation: adminV1.OperationAdminPortalServiceGetMyPermissionCode, Permission: "perm-code:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/initial-context", Operation: adminV1.OperationAdminPortalServiceGetInitialContext, Permission: "initial-context:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// LoginPolicyService
		{Method: http.MethodGet, Path: "/api/admin/v1/login-policies", Operation: adminV1.OperationLoginPolicyServiceList, Permission: "login-policy:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/login-policies/{id}", Operation: adminV1.OperationLoginPolicyServiceGet, Permission: "login-policy:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/login-policies", Operation: adminV1.OperationLoginPolicyServiceCreate, Permission: "login-policy:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/login-policies/{id}", Operation: adminV1.OperationLoginPolicyServiceUpdate, Permission: "login-policy:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/login-policies/{id}", Operation: adminV1.OperationLoginPolicyServiceDelete, Permission: "login-policy:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// DictTypeService
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/types", Operation: adminV1.OperationDictTypeServiceList, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/types/code/{code}", Operation: adminV1.OperationDictTypeServiceGet, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/types/{id}", Operation: adminV1.OperationDictTypeServiceGet, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/dict/types", Operation: adminV1.OperationDictTypeServiceCreate, Permission: "dict:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/dict/types/{id}", Operation: adminV1.OperationDictTypeServiceUpdate, Permission: "dict:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/dict/types", Operation: adminV1.OperationDictTypeServiceDelete, Permission: "dict:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// DictEntryService
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/entries", Operation: adminV1.OperationDictEntryServiceList, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/dict/entries", Operation: adminV1.OperationDictEntryServiceCreate, Permission: "dict:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/dict/entries/{id}", Operation: adminV1.OperationDictEntryServiceUpdate, Permission: "dict:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/dict/entries", Operation: adminV1.OperationDictEntryServiceDelete, Permission: "dict:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/entries/by-type-code", Operation: adminV1.OperationDictEntryServiceListByTypeCode, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// LanguageService
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/langs", Operation: adminV1.OperationLanguageServiceList, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/dict/langs/{id}", Operation: adminV1.OperationLanguageServiceGet, Permission: "dict:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/dict/langs", Operation: adminV1.OperationLanguageServiceCreate, Permission: "dict:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/dict/langs/{id}", Operation: adminV1.OperationLanguageServiceUpdate, Permission: "dict:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/dict/langs", Operation: adminV1.OperationLanguageServiceDelete, Permission: "dict:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/dict/langs/batch", Operation: adminV1.OperationLanguageServiceBatchCreate, Permission: "dict:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// ApiService
		{Method: http.MethodGet, Path: "/api/admin/v1/apis", Operation: adminV1.OperationApiServiceList, Permission: "api:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/apis/{id}", Operation: adminV1.OperationApiServiceGet, Permission: "api:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/apis", Operation: adminV1.OperationApiServiceCreate, Permission: "api:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/apis/{id}", Operation: adminV1.OperationApiServiceUpdate, Permission: "api:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/apis/{id}", Operation: adminV1.OperationApiServiceDelete, Permission: "api:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/apis/sync", Operation: adminV1.OperationApiServiceSyncApis, Permission: "api:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/apis/walk-route", Operation: adminV1.OperationApiServiceGetWalkRouteData, Permission: "api:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// MenuService
		{Method: http.MethodGet, Path: "/api/admin/v1/menus", Operation: adminV1.OperationMenuServiceList, Permission: "menu:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/menus/{id}", Operation: adminV1.OperationMenuServiceGet, Permission: "menu:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/menus", Operation: adminV1.OperationMenuServiceCreate, Permission: "menu:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/menus/{id}", Operation: adminV1.OperationMenuServiceUpdate, Permission: "menu:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/menus/{id}", Operation: adminV1.OperationMenuServiceDelete, Permission: "menu:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/menus/sync", Operation: adminV1.OperationMenuServiceSyncMenus, Permission: "menu:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// PermissionService
		{Method: http.MethodGet, Path: "/api/admin/v1/permissions", Operation: adminV1.OperationPermissionServiceList, Permission: "permission:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/permissions/{id}", Operation: adminV1.OperationPermissionServiceGet, Permission: "permission:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/permissions", Operation: adminV1.OperationPermissionServiceCreate, Permission: "permission:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/permissions/{id}", Operation: adminV1.OperationPermissionServiceUpdate, Permission: "permission:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/permissions/{id}", Operation: adminV1.OperationPermissionServiceDelete, Permission: "permission:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/permissions/sync:perms", Operation: adminV1.OperationPermissionServiceSyncPermissions, Permission: "permission:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// PermissionGroupService
		{Method: http.MethodGet, Path: "/api/admin/v1/permission-groups", Operation: adminV1.OperationPermissionGroupServiceList, Permission: "permission-group:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/permission-groups/{id}", Operation: adminV1.OperationPermissionGroupServiceGet, Permission: "permission-group:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/permission-groups", Operation: adminV1.OperationPermissionGroupServiceCreate, Permission: "permission-group:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/permission-groups/{id}", Operation: adminV1.OperationPermissionGroupServiceUpdate, Permission: "permission-group:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/permission-groups/{id}", Operation: adminV1.OperationPermissionGroupServiceDelete, Permission: "permission-group:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// PolicyEvaluationLogService
		{Method: http.MethodGet, Path: "/api/admin/v1/policy-evaluation-logs", Operation: adminV1.OperationPolicyEvaluationLogServiceList, Permission: "policy-evaluation-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/policy-evaluation-logs/{id}", Operation: adminV1.OperationPolicyEvaluationLogServiceGet, Permission: "policy-evaluation-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// PermissionAuditLogService
		{Method: http.MethodGet, Path: "/api/admin/v1/permission-audit-logs", Operation: adminV1.OperationPermissionAuditLogServiceList, Permission: "permission-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/permission-audit-logs/{id}", Operation: adminV1.OperationPermissionAuditLogServiceGet, Permission: "permission-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// UserService
		{Method: http.MethodGet, Path: "/api/admin/v1/users", Operation: adminV1.OperationUserServiceList, Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/users/username/{username}", Operation: adminV1.OperationUserServiceGet, Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/users/{id}", Operation: adminV1.OperationUserServiceGet, Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/users", Operation: adminV1.OperationUserServiceCreate, Permission: "user:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/users/{id}", Operation: adminV1.OperationUserServiceUpdate, Permission: "user:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/users/username/{username}", Operation: adminV1.OperationUserServiceDelete, Permission: "user:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/users/{id}", Operation: adminV1.OperationUserServiceDelete, Permission: "user:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/users:exists", Operation: adminV1.OperationUserServiceUserExists, Permission: "user:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/users/{user_id}/password", Operation: adminV1.OperationUserServiceEditUserPassword, Permission: "user:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// OrgUnitService
		{Method: http.MethodGet, Path: "/api/admin/v1/org-units", Operation: adminV1.OperationOrgUnitServiceList, Permission: "org-unit:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/org-units/{id}", Operation: adminV1.OperationOrgUnitServiceGet, Permission: "org-unit:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/org-units", Operation: adminV1.OperationOrgUnitServiceCreate, Permission: "org-unit:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/org-units/{id}", Operation: adminV1.OperationOrgUnitServiceUpdate, Permission: "org-unit:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/org-units/{id}", Operation: adminV1.OperationOrgUnitServiceDelete, Permission: "org-unit:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// RoleService
		{Method: http.MethodGet, Path: "/api/admin/v1/roles", Operation: adminV1.OperationRoleServiceList, Permission: "role:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/roles/{id}", Operation: adminV1.OperationRoleServiceGet, Permission: "role:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/roles", Operation: adminV1.OperationRoleServiceCreate, Permission: "role:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/roles/{id}", Operation: adminV1.OperationRoleServiceUpdate, Permission: "role:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/roles/{id}", Operation: adminV1.OperationRoleServiceDelete, Permission: "role:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// PositionService
		{Method: http.MethodGet, Path: "/api/admin/v1/positions", Operation: adminV1.OperationPositionServiceList, Permission: "position:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/positions/{id}", Operation: adminV1.OperationPositionServiceGet, Permission: "position:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/positions", Operation: adminV1.OperationPositionServiceCreate, Permission: "position:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/positions/{id}", Operation: adminV1.OperationPositionServiceUpdate, Permission: "position:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/positions/{id}", Operation: adminV1.OperationPositionServiceDelete, Permission: "position:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// LoginAuditLogService
		{Method: http.MethodGet, Path: "/api/admin/v1/login-audit-logs", Operation: adminV1.OperationLoginAuditLogServiceList, Permission: "login-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/login-audit-logs/{id}", Operation: adminV1.OperationLoginAuditLogServiceGet, Permission: "login-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// ApiAuditLogService
		{Method: http.MethodGet, Path: "/api/admin/v1/api-audit-logs", Operation: adminV1.OperationApiAuditLogServiceList, Permission: "api-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/api-audit-logs/{id}", Operation: adminV1.OperationApiAuditLogServiceGet, Permission: "api-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// OperationAuditLogService
		{Method: http.MethodGet, Path: "/api/admin/v1/operation-audit-logs", Operation: adminV1.OperationOperationAuditLogServiceList, Permission: "operation-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/operation-audit-logs/{id}", Operation: adminV1.OperationOperationAuditLogServiceGet, Permission: "operation-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// DataAccessAuditLogService
		{Method: http.MethodGet, Path: "/api/admin/v1/data-access-audit-logs", Operation: adminV1.OperationDataAccessAuditLogServiceList, Permission: "datum-access-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/data-access-audit-logs/{id}", Operation: adminV1.OperationDataAccessAuditLogServiceGet, Permission: "datum-access-audit-log:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// RedisCacheMonitorService
		{Method: http.MethodGet, Path: "/api/admin/v1/redis-cache-monitor", Operation: adminV1.OperationRedisCacheMonitorServiceGet, Permission: "redi-cache-monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// ServerMonitorService
		{Method: http.MethodGet, Path: "/api/admin/v1/server-monitor", Operation: adminV1.OperationServerMonitorServiceGet, Permission: "server-monitor:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// NotificationChannelService
		{Method: http.MethodGet, Path: "/api/admin/v1/notification-channels", Operation: adminV1.OperationNotificationChannelServiceListNotificationChannel, Permission: "notification-channel:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/notification-channels/{id}", Operation: adminV1.OperationNotificationChannelServiceGetNotificationChannel, Permission: "notification-channel:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/notification-channels", Operation: adminV1.OperationNotificationChannelServiceCreateNotificationChannel, Permission: "notification-channel:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/notification-channels/{id}", Operation: adminV1.OperationNotificationChannelServiceUpdateNotificationChannel, Permission: "notification-channel:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/notification-channels/{id}", Operation: adminV1.OperationNotificationChannelServiceDeleteNotificationChannel, Permission: "notification-channel:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/notification-channels/{id}/send-test-email", Operation: adminV1.OperationNotificationChannelServiceSendTestEmail, Permission: "notification-channel:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// NotificationService
		{Method: http.MethodGet, Path: "/api/admin/v1/notification-deliveries", Operation: adminV1.OperationNotificationServiceListNotificationDelivery, Permission: "notification-delivery:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/notification-deliveries/{id}", Operation: adminV1.OperationNotificationServiceGetNotificationDelivery, Permission: "notification-delivery:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// OnlineSessionService
		{Method: http.MethodGet, Path: "/api/admin/v1/online-session/sessions", Operation: adminV1.OperationOnlineSessionServiceListOnlineSession, Permission: "online-session:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/online-session/force-logout", Operation: adminV1.OperationOnlineSessionServiceForceLogoutSession, Permission: "online-session:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		{Method: http.MethodGet, Path: "/api/admin/v1/online-session/my-sessions", Operation: adminV1.OperationOnlineSessionServiceListMyOnlineSession, Permission: "online-session:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/online-session/my-sessions/revoke", Operation: adminV1.OperationOnlineSessionServiceRevokeMyOnlineSession, Permission: "online-session:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseSecurity},
		// DashboardService
		{Method: http.MethodGet, Path: "/api/admin/v1/dashboard/overview", Operation: adminV1.OperationDashboardServiceGetOverview, Permission: "dashboard:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/dashboard/login-trend", Operation: adminV1.OperationDashboardServiceGetLoginTrend, Permission: "dashboard:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/dashboard/operation-action-distribution", Operation: adminV1.OperationDashboardServiceGetOperationActionDistribution, Permission: "dashboard:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/dashboard/login-status-distribution", Operation: adminV1.OperationDashboardServiceGetLoginStatusDistribution, Permission: "dashboard:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		// FileService
		{Method: http.MethodGet, Path: "/api/admin/v1/files", Operation: adminV1.OperationFileServiceList, Permission: "file:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/files/{id}", Operation: adminV1.OperationFileServiceGet, Permission: "file:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/files", Operation: adminV1.OperationFileServiceCreate, Permission: "file:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/files/{id}", Operation: adminV1.OperationFileServiceUpdate, Permission: "file:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/files/{id}", Operation: adminV1.OperationFileServiceDelete, Permission: "file:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// InternalMessageService
		{Method: http.MethodGet, Path: "/api/admin/v1/internal-message/messages", Operation: adminV1.OperationInternalMessageServiceListMessage, Permission: "internal-message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/internal-message/messages/{id}", Operation: adminV1.OperationInternalMessageServiceGetMessage, Permission: "internal-message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPut, Path: "/api/admin/v1/internal-message/messages/{id}", Operation: adminV1.OperationInternalMessageServiceUpdateMessage, Permission: "internal-message:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/internal-message/messages/{id}", Operation: adminV1.OperationInternalMessageServiceDeleteMessage, Permission: "internal-message:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/internal-message/send", Operation: adminV1.OperationInternalMessageServiceSendMessage, Permission: "internal-message:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/internal-message/revoke", Operation: adminV1.OperationInternalMessageServiceRevokeMessage, Permission: "internal-message:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// InternalMessageCategoryService
		{Method: http.MethodGet, Path: "/api/admin/v1/internal-message/categories", Operation: adminV1.OperationInternalMessageCategoryServiceList, Permission: "internal-message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/internal-message/categories/{id}", Operation: adminV1.OperationInternalMessageCategoryServiceGet, Permission: "internal-message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/internal-message/categories", Operation: adminV1.OperationInternalMessageCategoryServiceCreate, Permission: "internal-message:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/internal-message/categories/{id}", Operation: adminV1.OperationInternalMessageCategoryServiceUpdate, Permission: "internal-message:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/internal-message/categories/{id}", Operation: adminV1.OperationInternalMessageCategoryServiceDelete, Permission: "internal-message:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// InternalMessageRecipientService
		{Method: http.MethodGet, Path: "/api/admin/v1/internal-message/inbox", Operation: adminV1.OperationInternalMessageRecipientServiceListUserInbox, Permission: "internal-message:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/internal-message/inbox/delete", Operation: adminV1.OperationInternalMessageRecipientServiceDeleteNotificationFromInbox, Permission: "internal-message:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/internal-message/read", Operation: adminV1.OperationInternalMessageRecipientServiceMarkNotificationAsRead, Permission: "internal-message:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/internal-message/status", Operation: adminV1.OperationInternalMessageRecipientServiceMarkNotificationsStatus, Permission: "internal-message:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// NotificationRuleService
		{Method: http.MethodGet, Path: "/api/admin/v1/notification-rules", Operation: adminV1.OperationNotificationRuleServiceListNotificationRule, Permission: "notification-rule:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/notification-rules/{id}", Operation: adminV1.OperationNotificationRuleServiceGetNotificationRule, Permission: "notification-rule:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/notification-rules", Operation: adminV1.OperationNotificationRuleServiceCreateNotificationRule, Permission: "notification-rule:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/notification-rules/{id}", Operation: adminV1.OperationNotificationRuleServiceUpdateNotificationRule, Permission: "notification-rule:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/notification-rules/{id}", Operation: adminV1.OperationNotificationRuleServiceDeleteNotificationRule, Permission: "notification-rule:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/notification-rules/{id}/test-dispatch", Operation: adminV1.OperationNotificationRuleServiceTestDispatchNotification, Permission: "notification-rule:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// AccessKeyService
		{Method: http.MethodGet, Path: "/api/admin/v1/access-keys", Operation: adminV1.OperationAccessKeyServiceList, Permission: "access-key:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/access-keys/{id}", Operation: adminV1.OperationAccessKeyServiceGet, Permission: "access-key:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/access-keys", Operation: adminV1.OperationAccessKeyServiceCreate, Permission: "access-key:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/access-keys/{id}", Operation: adminV1.OperationAccessKeyServiceUpdate, Permission: "access-key:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/access-keys/{id}", Operation: adminV1.OperationAccessKeyServiceDelete, Permission: "access-key:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/access-keys/{id}/secret", Operation: adminV1.OperationAccessKeyServiceResetSecret, Permission: "access-key:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/access-keys/token", Operation: adminV1.OperationAccessKeyServiceIssueToken, Public: true, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseSecurity},
		// ConfigService
		{Method: http.MethodGet, Path: "/api/admin/v1/configs", Operation: adminV1.OperationConfigServiceList, Permission: "config:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/configs/{id}", Operation: adminV1.OperationConfigServiceGet, Permission: "config:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/configs", Operation: adminV1.OperationConfigServiceCreate, Permission: "config:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/configs/{id}", Operation: adminV1.OperationConfigServiceUpdate, Permission: "config:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodDelete, Path: "/api/admin/v1/configs/{id}", Operation: adminV1.OperationConfigServiceDelete, Permission: "config:delete", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		// FileTransferService
		{Method: http.MethodPost, Path: "/api/admin/v1/file/upload", Operation: OperationFileTransferServicePostUploadFile, Permission: "file:create", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/file/upload", Operation: OperationFileTransferServicePutUploadFile, Permission: "file:edit", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/file/download", Operation: OperationFileTransferServiceDownloadFile, Permission: "file:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/file/image", Operation: OperationFileTransferServiceImage, Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
	}
}
