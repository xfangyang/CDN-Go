//go:build integration

package data

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/userrole"
	"cdn-go/pkg/constants"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"encoding/base64"
	"errors"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	entCrud "github.com/tx7do/go-crud/entgo"
	utilcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"sync"
	"sync/atomic"
	"testing"
)

func TestM201PostgresIdentityTransactions_R_AUTH_05_08(t *testing.T) {
	client := idempotencyPostgres(t)
	wrapped := entCrud.NewEntClient[*ent.Client](client, nil)
	ctx := appViewer.NewSystemViewerContext(context.Background())
	bctx := bootstrap.NewContextWithParam(ctx, nil, nil, bLogger.NopLogger())
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { require.NoError(t, rdb.Close()) })
	credentials := NewUserCredentialRepoForTest(wrapped, password.NewBCryptCrypto(), NewConfigRepoForTest(wrapped, rdb))
	users := NewUserRepo(bctx, wrapped, NewUserRoleRepo(bctx, wrapped), NewUserOrgUnitRepo(bctx, wrapped), NewUserPositionRepo(bctx, wrapped), nil)
	roles := NewRoleRepoForTest(wrapped)
	security := NewAccountSecurityRepo(wrapped, users, roles, credentials)
	super, err := client.Role.Create().SetTenantID(0).SetName("test-only-super").SetCode(constants.SuperAdminRoleCode).Save(ctx)
	require.NoError(t, err)
	customer, err := client.Role.Create().SetTenantID(0).SetName("test-only-customer").SetCode(constants.CustomerRoleCode).Save(ctx)
	require.NoError(t, err)
	legacy, err := client.Role.Create().SetTenantID(0).SetName("test-only-legacy").SetCode(constants.PlatformAdminRoleCode).Save(ctx)
	require.NoError(t, err)
	const initial = "Test-only-initial-password7!"
	seeds := []*authenticationV1.UserCredential{{TenantId: trans.Ptr(uint32(0)), IdentityType: authenticationV1.UserCredential_USERNAME.Enum(), Identifier: trans.Ptr("test-only-first-admin"), CredentialType: authenticationV1.UserCredential_PASSWORD_HASH.Enum(), Credential: trans.Ptr(initial), Status: authenticationV1.UserCredential_ENABLED.Enum()}}
	account, err := credentials.CreateUserWithCredentials(ctx, users, &identityV1.User{TenantId: trans.Ptr(uint32(0)), Username: trans.Ptr("test-only-first-admin"), RoleIds: []uint32{super.ID}, Status: identityV1.User_NORMAL.Enum()}, seeds)
	require.NoError(t, err)
	state, err := security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.True(t, state.MustChangePassword)
	ticket := biz.InitialPasswordTicket{UserID: account.GetId(), Audience: "cdn-admin", Version: state.Version}
	encode := func(value string) string {
		raw, err := utilcrypto.AesEncrypt([]byte(value), utilcrypto.DefaultAESKey, nil)
		require.NoError(t, err)
		return base64.StdEncoding.EncodeToString(raw)
	}
	require.Error(t, security.CompleteInitialPassword(ctx, ticket, encode(initial)))
	require.Error(t, security.CompleteInitialPassword(ctx, biz.InitialPasswordTicket{UserID: account.GetId(), Audience: "cdn-user", Version: state.Version}, encode("Test-only-new-password1!")))
	fail := true
	client.AccountSecurity.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpUpdateOne) {
				return nil, errors.New("injected security write failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	require.Error(t, security.CompleteInitialPassword(ctx, ticket, encode("Test-only-new-password1!")))
	_, err = credentials.FindUserCredential(ctx, 0, authenticationV1.UserCredential_USERNAME, "test-only-first-admin", initial, false)
	require.NoError(t, err)
	state, err = security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.True(t, state.MustChangePassword)
	require.Equal(t, ticket.Version, state.Version)
	fail = false
	var wins atomic.Int32
	var group sync.WaitGroup
	for _, password := range []string{"Test-only-new-password1!", "Test-only-new-password2!"} {
		encrypted := encode(password)
		group.Go(func() {
			if security.CompleteInitialPassword(ctx, ticket, encrypted) == nil {
				wins.Add(1)
			}
		})
	}
	group.Wait()
	require.Equal(t, int32(1), wins.Load())
	state, err = security.Security(ctx, account.GetId())
	require.NoError(t, err)
	require.False(t, state.MustChangePassword)
	require.Equal(t, ticket.Version+1, state.Version)
	require.Error(t, security.CompleteInitialPassword(ctx, ticket, encode("Test-only-new-password3!")))
	require.Error(t, security.ValidateRefreshIdentity(ctx, account.GetId(), "cdn-admin", ticket.Version))
	require.NoError(t, security.ValidateRefreshIdentity(ctx, account.GetId(), "cdn-admin", state.Version))
	// Generic updates cannot turn a customer into an administrator, even with a misleading field mask.
	user, err := users.Create(ctx, &identityV1.CreateUserRequest{Data: &identityV1.User{Username: trans.Ptr("test-only-customer"), TenantId: trans.Ptr(uint32(0)), UserType: trans.Ptr("CUSTOMER"), Status: identityV1.User_NORMAL.Enum(), RoleIds: []uint32{customer.ID}}})
	require.NoError(t, err)
	require.Error(t, users.Update(ctx, &identityV1.UpdateUserRequest{Id: user.GetId(), Data: &identityV1.User{UserType: trans.Ptr("ADMIN"), RoleIds: []uint32{customer.ID}}}))
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	require.Error(t, checkAccountRoles(ctx, tx, user.GetId(), "CUSTOMER", []uint32{super.ID}))
	require.NoError(t, tx.Rollback())
	// Legacy seed handoff preserves the existing ID and does not re-grant a removed role on restart.
	old, err := client.User.Create().SetUsername("admin").SetTenantID(0).Save(ctx)
	require.NoError(t, err)
	require.NoError(t, client.UserRole.Create().SetUserID(old.ID).SetTenantID(0).SetRoleID(legacy.ID).Exec(ctx))
	require.NoError(t, security.InitializeSeedAdminRole(ctx))
	require.True(t, client.UserRole.Query().Where(userrole.UserIDEQ(old.ID), userrole.RoleIDEQ(super.ID)).ExistX(ctx))
	_, err = client.UserRole.Delete().Where(userrole.UserIDEQ(old.ID), userrole.RoleIDEQ(super.ID)).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, security.InitializeSeedAdminRole(ctx))
	require.False(t, client.UserRole.Query().Where(userrole.UserIDEQ(old.ID), userrole.RoleIDEQ(super.ID)).ExistX(ctx))
	oldState, err := client.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(old.ID))).Only(ctx)
	require.NoError(t, err)
	require.False(t, oldState.MustChangePassword)
}
