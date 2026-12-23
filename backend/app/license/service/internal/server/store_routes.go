package server

import (
	admin "cdn-go/api/gen/go/license/admin/service/v1"
	store "cdn-go/api/gen/go/license/store/service/v1"
	"cdn-go/pkg/routepolicy"
)

func storeRoutes() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "POST", Path: "/license/store/v1/auth/verify", Operation: store.OperationStoreAuthServiceVerify, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "GET", Path: "/license/admin/v1/store-settings/mail-deliveries", Operation: admin.OperationStoreSettingServiceListMail, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_store_setting:read"},
		{Method: "POST", Path: "/license/store/v1/auth/email-code", Operation: store.OperationStoreAuthServiceSendCode, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "POST", Path: "/license/store/v1/auth/register", Operation: store.OperationStoreAuthServiceRegister, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "POST", Path: "/license/store/v1/auth/login", Operation: store.OperationStoreAuthServiceLogin, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "POST", Path: "/license/store/v1/auth/reset-password", Operation: store.OperationStoreAuthServiceResetPassword, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseSecurity, Public: true},
		{Method: "GET", Path: "/license/store/v1/auth/me", Operation: store.OperationStoreAuthServiceMe, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/auth/logout", Operation: store.OperationStoreAuthServiceLogout, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/auth/totp/enroll", Operation: store.OperationStoreAuthServiceEnrollTOTP, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/auth/totp", Operation: store.OperationStoreAuthServiceSetTOTP, Portal: routepolicy.PortalUser, License: routepolicy.LicenseSecurity, Permission: "cdn:license_store:access"},
		{Method: "GET", Path: "/license/store/v1/catalog/site", Operation: store.OperationStoreCatalogServiceSite, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead, Public: true},
		{Method: "GET", Path: "/license/store/v1/catalog/packages", Operation: store.OperationStoreCatalogServicePackages, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead, Public: true},
		{Method: "GET", Path: "/license/store/v1/catalog/wallets", Operation: store.OperationStoreCatalogServiceWallets, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead, Public: true},
		{Method: "GET", Path: "/license/store/v1/orders", Operation: store.OperationStoreOrderServiceList, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "GET", Path: "/license/store/v1/orders/{id}", Operation: store.OperationStoreOrderServiceGet, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/orders", Operation: store.OperationStoreOrderServiceCreate, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/orders/{id}/proof", Operation: store.OperationStoreOrderServiceSubmitProof, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/orders/{id}/cancel", Operation: store.OperationStoreOrderServiceCancel, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/orders/{id}/claim", Operation: store.OperationStoreOrderServiceClaim, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "GET", Path: "/license/store/v1/licenses", Operation: store.OperationStoreLicenseServiceList, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "GET", Path: "/license/store/v1/licenses/{id}", Operation: store.OperationStoreLicenseServiceGet, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "GET", Path: "/license/store/v1/licenses/{id}/binding", Operation: store.OperationSelfServiceGetBinding, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/licenses/{id}/binding/ip", Operation: store.OperationSelfServiceChangeIP, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/licenses/{id}/binding/clear-machine", Operation: store.OperationSelfServiceClearMachine, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/store/v1/licenses/{id}/claim", Operation: store.OperationSelfServiceClaimActivation, Portal: routepolicy.PortalUser, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store:access"},
		{Method: "GET", Path: "/license/admin/v1/store-settings", Operation: admin.OperationStoreSettingServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_store_setting:read"},
		{Method: "PUT", Path: "/license/admin/v1/store-settings", Operation: admin.OperationStoreSettingServiceSave, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store_setting:update"},
		{Method: "POST", Path: "/license/admin/v1/store-settings/test-mail", Operation: admin.OperationStoreSettingServiceTestMail, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store_setting:update"},
		{Method: "GET", Path: "/license/admin/v1/store-accounts", Operation: admin.OperationStoreAccountServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_store_account:read"},
		{Method: "POST", Path: "/license/admin/v1/store-accounts/{id}/customer", Operation: admin.OperationStoreAccountServiceLinkCustomer, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store_account:update"},
		{Method: "GET", Path: "/license/admin/v1/payment-wallets", Operation: admin.OperationPaymentWalletServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_payment_wallet:read"},
		{Method: "POST", Path: "/license/admin/v1/payment-wallets", Operation: admin.OperationPaymentWalletServiceCreate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_payment_wallet:create"},
		{Method: "PUT", Path: "/license/admin/v1/payment-wallets/{id}", Operation: admin.OperationPaymentWalletServiceUpdate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_payment_wallet:update"},
		{Method: "GET", Path: "/license/admin/v1/store-packages", Operation: admin.OperationStorePackageServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_store_package:read"},
		{Method: "POST", Path: "/license/admin/v1/store-packages", Operation: admin.OperationStorePackageServiceCreate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store_package:create"},
		{Method: "PUT", Path: "/license/admin/v1/store-packages/{id}", Operation: admin.OperationStorePackageServiceUpdate, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_store_package:update"},
		{Method: "GET", Path: "/license/admin/v1/orders", Operation: admin.OperationOrderServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_order:read"},
		{Method: "GET", Path: "/license/admin/v1/orders/{id}", Operation: admin.OperationOrderServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_order:read"},
		{Method: "POST", Path: "/license/admin/v1/orders/{id}/review", Operation: admin.OperationOrderServiceReview, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_order:review"},
	}
}
