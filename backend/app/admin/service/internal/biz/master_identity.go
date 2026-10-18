package biz

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/singletenant"
	"slices"
)

const CustomerRole = "cdn_customer"

// CheckMasterIdentity is shared by login, refresh, MFA and request validation. / 统一身份判定。
func CheckMasterIdentity(user *identityV1.User, audience string) error {
	if audience != appjwt.AudienceAdmin && audience != appjwt.AudienceUser {
		return authenticationV1.ErrorForbidden("invalid account portal")
	}
	if user == nil || user.GetId() == 0 || user.GetStatus() != identityV1.User_NORMAL {
		return authenticationV1.ErrorForbidden("account is unavailable")
	}
	if err := singletenant.Validate(uint64(user.GetTenantId())); err != nil {
		return err
	}
	if user.GetUserType() != appjwt.PortalUserType(audience) {
		return authenticationV1.ErrorForbidden("account belongs to another portal")
	}
	return nil
}

// CheckCustomerRoles prohibits a platform flag or injected administrator role. / 客户仅一个角色。
func CheckCustomerRoles(roles []string) error {
	if len(roles) != 1 || !slices.Contains(roles, CustomerRole) {
		return authenticationV1.ErrorForbidden("invalid customer role assignment")
	}
	return nil
}
