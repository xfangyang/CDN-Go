package data

import (
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/role"
	"cdn-go/app/admin/service/internal/data/ent/userrole"
	"cdn-go/pkg/constants"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"slices"
)

// checkAccountRoles applies to all repository callers, including field-mask updates. / 防止通用更新提升客户身份。
func checkAccountRoles(ctx context.Context, tx *ent.Tx, userID uint32, userType string, ids []uint32) error {
	roles, err := tx.Role.Query().Where(role.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	if len(roles) != len(ids) {
		return identityV1.ErrorBadRequest("some roles not found")
	}
	codes := make([]string, 0, len(roles))
	for _, item := range roles {
		if item.Code == nil {
			return identityV1.ErrorBadRequest("role code is missing")
		}
		if constants.IsReservedRoleCode(*item.Code) || constants.IsTemplateRoleCode(*item.Code) {
			return identityV1.ErrorForbidden("internal role cannot be assigned")
		}
		codes = append(codes, *item.Code)
		if *item.Code == constants.PlatformAdminRoleCode {
			// The compatibility role can only remain on its existing account.
			exists, err := tx.UserRole.Query().Where(userrole.UserIDEQ(userID), userrole.RoleIDEQ(item.ID)).Exist(ctx)
			if err != nil {
				return err
			}
			if userID == 0 || !exists {
				return identityV1.ErrorForbidden("compatibility role cannot be assigned")
			}
		}
	}
	if userType == appjwt.UserTypeCustomer {
		return biz.CheckCustomerRoles(codes)
	}
	if userType != appjwt.UserTypeAdmin || slices.Contains(codes, constants.CustomerRoleCode) {
		return identityV1.ErrorForbidden("role does not match account type")
	}
	return nil
}
