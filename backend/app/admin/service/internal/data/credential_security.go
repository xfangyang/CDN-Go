package data

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	"context"
	"errors"
)

// replaceCredential invalidates old sessions even when Redis revocation fails. / 密码与安全版本同事务。
func (r *UserCredentialRepo) replaceCredential(ctx context.Context, before *ent.UserCredential, hash string, history *string) (err error) {
	if before.UserID == nil || before.Credential == nil {
		return authenticationV1.ErrorBadRequest("credential owner is missing")
	}
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err = ensureAccountSecurity(ctx, tx.Client(), *before.UserID); err != nil {
		return err
	}
	// The revision update locks the row before the credential write, matching initial-password ordering.
	if _, err = tx.AccountSecurity.Update().Where(accountsecurity.UserIDEQ(uint64(*before.UserID))).AddVersion(1).Save(ctx); err != nil {
		return err
	}
	count, err := tx.UserCredential.Update().Where(usercredential.IDEQ(before.ID), usercredential.UserIDEQ(*before.UserID), usercredential.CredentialEQ(*before.Credential)).SetCredential(hash).SetNillableExtraInfo(history).Save(ctx)
	if err != nil {
		return err
	}
	if count != 1 {
		return authenticationV1.ErrorForbidden("password changed concurrently")
	}
	return tx.Commit()
}
