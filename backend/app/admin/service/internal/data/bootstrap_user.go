package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"github.com/tx7do/go-utils/trans"
)

// CreateUserWithCredentials 原子创建账号、角色和凭据。 / CreateUserWithCredentials atomically creates an account, roles and credentials.
// 不修改现有账号；RoleIds 必须是真实数据库 ID。 / Existing accounts stay unchanged; RoleIds must contain resolved database IDs.
func (r *UserCredentialRepo) CreateUserWithCredentials(ctx context.Context, users UserRepo, user *identityV1.User, credentials []*authenticationV1.UserCredential) (created *identityV1.User, err error) {
	if users == nil || user == nil || len(credentials) == 0 {
		return nil, identityV1.ErrorBadRequest("user and initial credentials are required")
	}
	// 开事务前读取配置并哈希，避免单连接池内等待自己释放连接。 / Read configuration and hash before opening the transaction to avoid pool starvation.
	prepared := make([]*authenticationV1.UserCredential, len(credentials))
	for i, credential := range credentials {
		if credential == nil {
			return nil, authenticationV1.ErrorBadRequest("initial credential is required")
		}
		prepared[i] = proto.Clone(credential).(*authenticationV1.UserCredential)
		if err = r.prepareCredentialData(ctx, prepared[i]); err != nil {
			return nil, err
		}
	}
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin default account transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
				err = errors.Join(err, fmt.Errorf("rollback default account transaction: %w", rollbackErr))
			}
			created = nil
		}
	}()
	// 克隆输入，避免仓储规范化改写种子或重试数据。 / Clone inputs so repository normalization cannot mutate seeds or retry data.
	created, err = users.CreateWithTx(ctx, tx, proto.Clone(user).(*identityV1.User))
	if err != nil {
		return nil, err
	}
	if created == nil || created.GetId() == 0 {
		return nil, identityV1.ErrorInternalServerError("default account ID is missing")
	}
	for _, credential := range prepared {
		credential.UserId = trans.Ptr(created.GetId())
		if err = r.insertPreparedCredentialWithTx(ctx, tx, credential); err != nil {
			return nil, err
		}
	}
	// R-AUTH-05: only the newly seeded account is restricted; existing accounts are untouched.
	if err = tx.AccountSecurity.Create().SetUserID(uint64(created.GetId())).SetMustChangePassword(true).SetSeedRoleMigrated(true).Exec(ctx); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit default account transaction: %w", err)
	}
	committed = true
	return created, nil
}

// CreateInitialCredentials repairs an account with no credentials atomically with its first-login gate.
func (r *UserCredentialRepo) CreateInitialCredentials(ctx context.Context, userID uint32, seeds []*authenticationV1.UserCredential) (err error) {
	if userID == 0 || len(seeds) == 0 {
		return authenticationV1.ErrorBadRequest("initial credential owner is missing")
	}
	prepared := make([]*authenticationV1.UserCredential, len(seeds))
	for i, seed := range seeds {
		prepared[i] = proto.Clone(seed).(*authenticationV1.UserCredential)
		prepared[i].UserId = trans.Ptr(userID)
		if err := r.prepareCredentialData(ctx, prepared[i]); err != nil {
			return err
		}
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
	for _, credential := range prepared {
		if err = r.insertPreparedCredentialWithTx(ctx, tx, credential); err != nil {
			return err
		}
	}
	if err = ensureAccountSecurity(ctx, tx.Client(), userID); err != nil {
		return err
	}
	if _, err = tx.AccountSecurity.Update().Where(accountsecurity.UserIDEQ(uint64(userID))).SetMustChangePassword(true).AddVersion(1).Save(ctx); err != nil {
		return err
	}
	return tx.Commit()
}
