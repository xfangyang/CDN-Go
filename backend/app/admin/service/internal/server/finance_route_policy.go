package server

import (
	"net/http"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// These operations claim a receipt before checking the license in the write transaction.
func financeWriteChecksLicenseInTransaction(operation string) bool {
	switch operation {
	case admin.OperationFinanceServiceApproveRecharge, admin.OperationFinanceServiceRejectRecharge, admin.OperationFinanceServiceAdjustBalance,
		admin.OperationReceivableServiceCreate, admin.OperationReceivableServiceSettle,
		user.OperationMyFinanceServiceCreateRecharge, user.OperationMyFinanceServiceSubmitRechargeProof, user.OperationMyFinanceServiceCancelRecharge:
		return true
	default:
		return false
	}
}

func financeRoutePolicies() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: http.MethodGet, Path: "/api/admin/v1/payment-wallets", Operation: admin.OperationFinanceServiceListWallets, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/payment-wallets/{id}", Operation: admin.OperationFinanceServiceGetWallet, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/payment-wallets", Operation: admin.OperationFinanceServiceCreateWallet, Permission: "cdn:finance:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPut, Path: "/api/admin/v1/payment-wallets/{id}", Operation: admin.OperationFinanceServiceUpdateWallet, Permission: "cdn:finance:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/orders", Operation: admin.OperationFinanceServiceListOrders, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/orders/{id}", Operation: admin.OperationFinanceServiceGetOrder, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/receivables", Operation: admin.OperationReceivableServiceList, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/receivables", Operation: admin.OperationReceivableServiceCreate, Permission: "cdn:finance:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/receivables/{id}/settle", Operation: admin.OperationReceivableServiceSettle, Permission: "cdn:finance:manage", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/orders/{id}/approve", Operation: admin.OperationFinanceServiceApproveRecharge, Permission: "cdn:finance:approve", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/admin/v1/orders/{id}/reject", Operation: admin.OperationFinanceServiceRejectRecharge, Permission: "cdn:finance:approve", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/balance-transactions", Operation: admin.OperationFinanceServiceListBalanceTxns, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/balances/{user_id}", Operation: admin.OperationFinanceServiceGetBalance, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/admin/v1/balances/{user_id}/adjust", Operation: admin.OperationFinanceServiceAdjustBalance, Permission: "cdn:finance:adjust", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/admin/v1/recharge-statistics/time-zone", Operation: admin.OperationFinanceServiceGetRechargeStatisticsTimeZone, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/admin/v1/recharge-statistics", Operation: admin.OperationFinanceServiceRechargeStatistics, Permission: "cdn:finance:view", Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/user/v1/payment-wallets", Operation: user.OperationMyFinanceServiceListWallets, Permission: "cdn:my-finance:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/user/v1/orders", Operation: user.OperationMyFinanceServiceListOrders, Permission: "cdn:my-finance:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/user/v1/orders/{id}", Operation: user.OperationMyFinanceServiceGetOrder, Permission: "cdn:my-finance:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodPost, Path: "/api/user/v1/recharges", Operation: user.OperationMyFinanceServiceCreateRecharge, Permission: "cdn:my-finance:manage", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/user/v1/orders/{id}/proof", Operation: user.OperationMyFinanceServiceSubmitRechargeProof, Permission: "cdn:my-finance:manage", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: http.MethodPost, Path: "/api/user/v1/orders/{id}/cancel", Operation: user.OperationMyFinanceServiceCancelRecharge, Permission: "cdn:my-finance:manage", Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness},
		{Method: http.MethodGet, Path: "/api/user/v1/balance-transactions", Operation: user.OperationMyFinanceServiceListBalanceTxns, Permission: "cdn:my-finance:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/api/user/v1/balance", Operation: user.OperationMyFinanceServiceGetBalance, Permission: "cdn:my-finance:view", Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead},
	}
}
