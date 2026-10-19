package data

import (
	"cdn-go/pkg/routepolicy"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"sort"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	appViewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"
	passwordPolicy "cdn-go/pkg/password"
	entCrud "github.com/tx7do/go-crud/entgo"
	utilcrypto "github.com/tx7do/go-utils/crypto"
)

type AccountSecurityRepo struct {
	client      *ent.Client
	users       UserRepo
	roles       *RoleRepo
	credentials *UserCredentialRepo
}

func NewAccountSecurityRepo(client *entCrud.EntClient[*ent.Client], users UserRepo, roles *RoleRepo, credentials *UserCredentialRepo) *AccountSecurityRepo {
	return &AccountSecurityRepo{client: client.Client(), users: users, roles: roles, credentials: credentials}
}
func (r *AccountSecurityRepo) Security(ctx context.Context, userID uint32) (biz.AccountSecurity, error) {
	state, err := r.client.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(userID))).Only(ctx)
	if ent.IsNotFound(err) {
		if err := ensureAccountSecurity(ctx, r.client, userID); err != nil {
			return biz.AccountSecurity{}, err
		}
		state, err = r.client.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(userID))).Only(ctx)
	}
	if err != nil {
		return biz.AccountSecurity{}, err
	}
	return biz.AccountSecurity{UserID: userID, MustChangePassword: state.MustChangePassword, Version: state.Version}, nil
}

func ensureAccountSecurity(ctx context.Context, client *ent.Client, userID uint32) error {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	// Bulk insert does not demand RETURNING id when ON CONFLICT inserts no row.
	return client.AccountSecurity.CreateBulk(client.AccountSecurity.Create().SetUserID(uint64(userID))).OnConflictColumns(accountsecurity.FieldUserID).DoNothing().Exec(ctx)
}

// ValidateIdentity re-reads the account and security revision for every verified token. / 每次请求重验账号。
func (r *AccountSecurityRepo) ValidateIdentity(ctx context.Context, payload *authenticationV1.UserTokenPayload) error {
	if payload.GetAudience() == appjwt.AudienceOpen {
		if payload.GetUserType() != appjwt.UserTypeMachine || !slices.Equal(payload.GetRoles(), []string{"sys:machine"}) {
			return authenticationV1.ErrorForbidden("invalid machine identity")
		}
		return nil
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	user, err := r.users.Get(ctx, &identityV1.GetUserRequest{QueryBy: &identityV1.GetUserRequest_Id{Id: payload.GetUserId()}})
	if err != nil {
		return err
	}
	if err := biz.CheckMasterIdentity(user, payload.GetAudience()); err != nil {
		return err
	}
	state, err := r.Security(ctx, user.GetId())
	if err != nil {
		return err
	}
	if state.MustChangePassword || state.Version != payload.GetSecurityVersion() {
		return authenticationV1.ErrorUnauthorized("account security state changed")
	}
	ids, err := r.users.ListRoleIDsByUserID(ctx, user.GetId())
	if err != nil {
		return err
	}
	roles, err := r.roles.ListRoleCodesByRoleIds(ctx, ids)
	if err != nil {
		return err
	}
	claimed := slices.Clone(payload.GetRoles())
	sort.Strings(roles)
	sort.Strings(claimed)
	if !slices.Equal(roles, claimed) {
		return authenticationV1.ErrorUnauthorized("account roles changed")
	}
	if user.GetUserType() == appjwt.UserTypeCustomer {
		return biz.CheckCustomerRoles(roles)
	}
	return nil
}

// CompleteInitialPassword changes hash and security state in one locked transaction. / 原子改密与解除限制。
func (r *AccountSecurityRepo) CompleteInitialPassword(ctx context.Context, ticket biz.InitialPasswordTicket, encrypted string) (err error) {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	ctx = appViewer.NewSystemViewerContext(ctx)
	user, err := r.users.Get(ctx, &identityV1.GetUserRequest{QueryBy: &identityV1.GetUserRequest_Id{Id: ticket.UserID}})
	if err != nil {
		return err
	}
	if err := biz.CheckMasterIdentity(user, ticket.Audience); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return authenticationV1.ErrorBadRequest("invalid password format")
	}
	plain, err := utilcrypto.AesDecrypt(raw, utilcrypto.DefaultAESKey, nil)
	if err != nil {
		return authenticationV1.ErrorBadRequest("invalid password format")
	}
	defer clear(plain)
	credential, err := r.client.UserCredential.Query().Where(usercredential.UserIDEQ(ticket.UserID), usercredential.TenantIDEQ(0), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)).Only(ctx)
	if err != nil {
		return err
	}
	if credential.CredentialType == nil || credential.Credential == nil {
		return authenticationV1.ErrorUnauthorized("password credential unavailable")
	}
	if r.credentials.verifyCredential(credential.CredentialType, string(plain), *credential.Credential) {
		return authenticationV1.ErrorBadRequest("new password must differ from the initial password")
	}
	if err := r.credentials.checkPasswordHistory(ctx, credential, string(plain)); err != nil {
		return err
	}
	hash, err := r.credentials.prepareCredential(ctx, credential.CredentialType, string(plain))
	if err != nil {
		return err
	}
	history := appendPasswordHistory(credential.ExtraInfo, *credential.Credential, r.credentials.configRepo.GetConfigInt(ctx, passwordPolicy.ConfigKeyHistoryCount, passwordPolicy.DefaultHistoryCount))
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	state, err := tx.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(ticket.UserID))).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if !state.MustChangePassword || state.Version != ticket.Version {
		return authenticationV1.ErrorForbidden("initial password ticket is stale")
	}
	// A concurrent password change cannot be overwritten by a previously read hash.
	count, err := tx.UserCredential.Update().Where(usercredential.IDEQ(credential.ID), usercredential.UserIDEQ(ticket.UserID), usercredential.TenantIDEQ(0), usercredential.CredentialEQ(*credential.Credential)).SetCredential(hash).SetNillableExtraInfo(history).Save(ctx)
	if err != nil {
		return err
	}
	if count != 1 {
		return authenticationV1.ErrorForbidden("password changed concurrently")
	}
	if _, err = tx.AccountSecurity.UpdateOneID(state.ID).SetMustChangePassword(false).SetVersion(state.Version + 1).Save(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *AccountSecurityRepo) ValidateRefreshIdentity(ctx context.Context, userID uint32, audience string, version uint64) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	user, err := r.users.Get(ctx, &identityV1.GetUserRequest{QueryBy: &identityV1.GetUserRequest_Id{Id: userID}})
	if err != nil {
		return err
	}
	if err := biz.CheckMasterIdentity(user, audience); err != nil {
		return err
	}
	state, err := r.Security(ctx, userID)
	if err != nil {
		return err
	}
	if state.MustChangePassword || state.Version != version {
		return authenticationV1.ErrorForbidden("account security state changed")
	}
	return nil
}
