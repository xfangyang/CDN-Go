//go:build integration

package data

import (
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/usermfafactor"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
)

func TestM208PostgresRotationResumesAndVerifies(t *testing.T) {
	runM208Rotation(t, idempotencyPostgres(t, true), "postgres")
}

func TestM208PostgresRotationCASDoesNotOverwriteConcurrentCredentialChange(t *testing.T) {
	client := idempotencyPostgres(t, true)
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, current := m208Keys(t)
	aad := "master:totp:0:42"
	before, err := old.Seal(aad, []byte("TEST ONLY before concurrent edit"))
	require.NoError(t, err)
	row, err := client.UserMfaFactor.Create().SetTenantID(0).SetUserID(42).SetMethod(usermfafactor.MethodTotp).SetSecretHash(before).Save(ctx)
	require.NoError(t, err)
	concurrent, err := current.Seal(aad, []byte("TEST ONLY new credential must survive"))
	require.NoError(t, err)
	repo := NewSecretRotationRepo(client, nil, "postgres")
	_, err = repo.Batch(ctx, both.ActiveKeyID(), 100, func(record biz.SecretRecord) (string, error) {
		// A separate SQL connection commits while the rotation transaction holds its progress row.
		require.NoError(t, client.UserMfaFactor.UpdateOneID(row.ID).SetSecretHash(concurrent).Exec(ctx))
		return both.Seal(record.AAD, []byte("TEST ONLY stale rotation snapshot"))
	})
	require.ErrorContains(t, err, "CAS_CONFLICT")
	after, err := client.UserMfaFactor.Get(ctx, row.ID)
	require.NoError(t, err)
	require.Equal(t, concurrent, *after.SecretHash)
	progress, err := repo.Status(ctx)
	require.NoError(t, err)
	require.Empty(t, progress.TargetKeyID, "failed batch rolls back progress with its writes")
}
