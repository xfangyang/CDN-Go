package data

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	"context"
)

// VerifyPasswordAtRevision reads the revision BEFORE checking the current hash. / 防止并发改密刷新旧证明。
func (r *UserCredentialRepo) VerifyPasswordAtRevision(ctx context.Context, identifier, encrypted string) (uint32, uint64, error) {
	credential, err := r.entClient.Client().UserCredential.Query().Select(usercredential.FieldUserID).Where(usercredential.TenantIDEQ(0), usercredential.IdentifierEQ(identifier), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)).Only(ctx)
	if err != nil || credential.UserID == nil {
		// Preserve the existing dummy hash and public error behavior for missing accounts.
		uid, verifyErr := r.FindUserCredential(ctx, 0, authenticationV1.UserCredential_USERNAME, identifier, encrypted, true)
		if verifyErr == nil {
			verifyErr = authenticationV1.ErrorUnauthorized("credential changed concurrently")
		}
		return uid, 0, verifyErr
	}
	uid := *credential.UserID
	if err := ensureAccountSecurity(ctx, r.entClient.Client(), uid); err != nil {
		return 0, 0, err
	}
	state, err := r.entClient.Client().AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(uid))).Only(ctx)
	if err != nil {
		return 0, 0, err
	}
	verified, err := r.FindUserCredential(ctx, 0, authenticationV1.UserCredential_USERNAME, identifier, encrypted, true)
	if err != nil {
		return 0, 0, err
	}
	if verified != uid {
		return 0, 0, authenticationV1.ErrorUnauthorized("credential changed concurrently")
	}
	return uid, state.Version, nil
}
