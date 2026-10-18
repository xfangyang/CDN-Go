package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/proto"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
)

type bootstrapCommitFailure struct {
	UserRepo
	fail *bool
}

func (r bootstrapCommitFailure) CreateWithTx(ctx context.Context, tx *ent.Tx, user *identityV1.User) (*identityV1.User, error) {
	result, err := r.UserRepo.CreateWithTx(ctx, tx, user)
	if err == nil && *r.fail {
		tx.OnCommit(func(ent.Committer) ent.Committer {
			return ent.CommitFunc(func(context.Context, *ent.Tx) error { return errors.New("injected bootstrap commit failure") })
		})
	}
	return result, err
}

func bootstrapTestRepos(t *testing.T) (*UserCredentialRepo, UserRepo, context.Context) {
	t.Helper()
	credentials := newUserCredentialRepoSqlite(t)
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
	client := credentials.entClient
	users := NewUserRepo(ctx, client, NewUserRoleRepo(ctx, client), NewUserOrgUnitRepo(ctx, client), NewUserPositionRepo(ctx, client), nil)
	system := enttest.NewSystemViewerCtx(context.Background())
	require.NoError(t, client.Client().Role.Create().SetID(82).SetTenantID(0).SetCode("test-only-bootstrap-role").SetName("test-only-bootstrap-role").Exec(system))
	return credentials, users, system
}

func bootstrapTestSeeds() (*identityV1.User, []*authenticationV1.UserCredential) {
	user := &identityV1.User{TenantId: trans.Ptr(uint32(0)), Username: trans.Ptr("test-only-bootstrap-admin"), RoleIds: []uint32{82}, Status: identityV1.User_NORMAL.Enum()}
	credentials := []*authenticationV1.UserCredential{
		{UserId: trans.Ptr(uint32(999)), TenantId: trans.Ptr(uint32(0)), IdentityType: authenticationV1.UserCredential_USERNAME.Enum(), Identifier: trans.Ptr("test-only-bootstrap-admin"), CredentialType: authenticationV1.UserCredential_PASSWORD_HASH.Enum(), Credential: trans.Ptr("Test-only-password9!"), Status: authenticationV1.UserCredential_ENABLED.Enum()},
		{UserId: trans.Ptr(uint32(999)), TenantId: trans.Ptr(uint32(0)), IdentityType: authenticationV1.UserCredential_EMAIL.Enum(), Identifier: trans.Ptr("test-only-bootstrap@example.invalid"), CredentialType: authenticationV1.UserCredential_PASSWORD_HASH.Enum(), Credential: trans.Ptr("Test-only-password9!"), Status: authenticationV1.UserCredential_ENABLED.Enum()},
	}
	return user, credentials
}

// M0-03：凭据或提交等任一步失败均回滚账号和角色。 / Any failure, including credentials or commit, rolls back the account and roles.
func TestBootstrapUser_M0_03_AtomicRollbackAndRetry(t *testing.T) {
	for _, stage := range []string{"role", "credential", "commit"} {
		t.Run(stage, func(t *testing.T) {
			credentials, users, ctx := bootstrapTestRepos(t)
			user, seeds := bootstrapTestSeeds()
			beforeUser, beforeCredential := proto.Clone(user), proto.Clone(seeds[0])
			client := credentials.entClient.Client()
			fail := true
			boom := errors.New("injected bootstrap write failure")
			if stage == "role" {
				client.UserRole.Use(func(next ent.Mutator) ent.Mutator {
					return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
						if fail {
							return nil, boom
						}
						return next.Mutate(ctx, mutation)
					})
				})
			}
			if stage == "credential" {
				calls := 0
				client.UserCredential.Use(func(next ent.Mutator) ent.Mutator {
					return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
						calls++
						if fail && calls == 2 {
							return nil, boom
						}
						return next.Mutate(ctx, mutation)
					})
				})
			}
			if stage == "commit" {
				users = bootstrapCommitFailure{UserRepo: users, fail: &fail}
			}
			created, err := credentials.CreateUserWithCredentials(ctx, users, user, seeds)
			require.Error(t, err)
			require.Nil(t, created)
			assert.True(t, proto.Equal(beforeUser, user), "failed attempt changed user input")
			assert.True(t, proto.Equal(beforeCredential, seeds[0]), "failed attempt hashed shared seed")
			require.Zero(t, client.User.Query().CountX(ctx))
			require.Zero(t, client.UserRole.Query().CountX(ctx))
			require.Zero(t, client.UserCredential.Query().CountX(ctx))
			fail = false
			created, err = credentials.CreateUserWithCredentials(ctx, users, user, seeds)
			require.NoError(t, err)
			require.Positive(t, created.GetId())
			require.Equal(t, 1, client.User.Query().CountX(ctx))
			roles := client.UserRole.Query().AllX(ctx)
			require.Len(t, roles, 1)
			require.Equal(t, created.GetId(), *roles[0].UserID)
			require.Equal(t, uint32(82), *roles[0].RoleID)
			rows := client.UserCredential.Query().AllX(ctx)
			require.Len(t, rows, 2)
			for _, row := range rows {
				require.Equal(t, created.GetId(), *row.UserID)
				require.NotEqual(t, seeds[0].GetCredential(), *row.Credential)
			}
			assert.True(t, proto.Equal(beforeUser, user))
			assert.True(t, proto.Equal(beforeCredential, seeds[0]))
		})
	}
}

// M0-03：沿用密码校验，失败不残留半成品账号。 / Existing password validation leaves no partial account on failure.
func TestBootstrapUser_M0_03_PasswordValidationRollsBack(t *testing.T) {
	credentials, users, ctx := bootstrapTestRepos(t)
	user, seeds := bootstrapTestSeeds()
	seeds[0].Credential = trans.Ptr("weak")
	created, err := credentials.CreateUserWithCredentials(ctx, users, user, seeds)
	require.Error(t, err)
	require.Nil(t, created)
	require.Zero(t, credentials.entClient.Client().User.Query().CountX(ctx))
	require.Zero(t, credentials.entClient.Client().UserRole.Query().CountX(ctx))
	require.Zero(t, credentials.entClient.Client().UserCredential.Query().CountX(ctx))
}

// M0-03：单连接冷缓存也能完成账号事务且密码仅哈希一次。 / A single connection with a cold config cache completes bootstrap with one password hash.
func TestBootstrapUser_M0_03_SingleConnectionColdConfig(t *testing.T) {
	credentials, users, ctx := bootstrapTestRepos(t)
	credentials.entClient.DB().SetMaxOpenConns(1)
	require.Empty(t, credentials.configRepo.cache)
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	user, seeds := bootstrapTestSeeds()
	created, err := credentials.CreateUserWithCredentials(ctx, users, user, seeds)
	require.NoError(t, err)
	require.NoError(t, ctx.Err())
	require.Positive(t, created.GetId())
	rows, err := credentials.entClient.Client().UserCredential.Query().All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, len(seeds))
	for _, row := range rows {
		valid, err := credentials.passwordCrypto.Verify(seeds[0].GetCredential(), *row.Credential)
		require.NoError(t, err)
		require.True(t, valid, "stored credential must match the original password without double hashing")
	}
}
