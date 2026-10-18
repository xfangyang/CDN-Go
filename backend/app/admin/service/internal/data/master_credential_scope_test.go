package data

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
)

func TestM201PasswordWriteForcesOwner_R_AUTH_08(t *testing.T) {
	repo := newUserCredentialRepoSqlite(t)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	const old = "Test-only-current-password7!"
	const next = "Test-only-next-password8!"
	for _, uid := range []uint32{41, 42} {
		name := "test-only-current-owner"
		if uid == 42 {
			name = "test-only-other-owner"
		}
		require.NoError(t, repo.Create(ctx, &authenticationV1.CreateUserCredentialRequest{Data: &authenticationV1.UserCredential{UserId: trans.Ptr(uid), TenantId: trans.Ptr(uint32(0)), Identifier: trans.Ptr(name), Credential: trans.Ptr(old), IdentityType: authenticationV1.UserCredential_USERNAME.Enum(), CredentialType: authenticationV1.UserCredential_PASSWORD_HASH.Enum(), Status: authenticationV1.UserCredential_ENABLED.Enum()}}))
	}
	require.Error(t, repo.ChangeCredentialForUser(ctx, 41, &authenticationV1.ChangeCredentialRequest{IdentityType: authenticationV1.UserCredential_USERNAME, Identifier: "test-only-other-owner", OldCredential: old, NewCredential: next}))
	_, err := repo.FindUserCredential(ctx, 0, authenticationV1.UserCredential_USERNAME, "test-only-other-owner", old, false)
	require.NoError(t, err)
	require.NoError(t, repo.ChangeCredentialForUser(ctx, 41, &authenticationV1.ChangeCredentialRequest{IdentityType: authenticationV1.UserCredential_USERNAME, Identifier: "test-only-current-owner", OldCredential: old, NewCredential: next}))
	_, err = repo.FindUserCredential(ctx, 0, authenticationV1.UserCredential_USERNAME, "test-only-current-owner", next, false)
	require.NoError(t, err)
}
