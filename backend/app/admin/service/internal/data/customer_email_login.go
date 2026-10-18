package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
)

// ResolveVerifiedCustomerEmail never trusts sys_users.email alone. / 未验证联系方式不能登录。
func (r *UserCredentialRepo) ResolveVerifiedCustomerEmail(ctx context.Context, input string) (string, error) {
	email, err := biz.NormalizeMasterEmail(input)
	if err != nil {
		return input, nil
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	u, err := r.entClient.Client().User.Query().Where(user.EmailEQ(email), user.TenantIDEQ(0), user.UserTypeEQ("CUSTOMER")).Only(ctx)
	if ent.IsNotFound(err) {
		return input, nil
	}
	if err != nil {
		return "", err
	}
	verified, err := r.entClient.Client().CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(u.ID)), customerprofile.EmailVerifiedAtNotNil()).Exist(ctx)
	if err != nil {
		return "", err
	}
	alias, err := r.entClient.Client().UserCredential.Query().Where(usercredential.TenantIDEQ(0), usercredential.UserIDEQ(u.ID), usercredential.IdentityTypeEQ(usercredential.IdentityTypeEmail), usercredential.IdentifierEQ(email), usercredential.StatusEQ(usercredential.StatusEnabled)).Exist(ctx)
	if err != nil {
		return "", err
	}
	if !verified || !alias {
		return input, nil
	}
	return valueString(u.Username), nil
}
