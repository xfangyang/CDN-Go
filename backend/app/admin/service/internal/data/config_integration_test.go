//go:build integration

package data

import (
	"context"
	"strings"
	"sync"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/secretrotation"
	"github.com/stretchr/testify/require"
)

func TestM303PostgresAtomicChangeMergeAndRecovery(t *testing.T) {
	runM303Atomic(t, idempotencyPostgres(t), "postgres")
}
func TestM303PostgresReportsCapabilitiesReadOnlyAndDedup(t *testing.T) {
	runM303Reports(t, idempotencyPostgres(t), "postgres")
}
func TestM303PostgresProtectedRetentionAndDailyKeys(t *testing.T) {
	runM303Retention(t, idempotencyPostgres(t), "postgres")
}
func TestM303PostgresSHAKeyRotation(t *testing.T) {
	runM303Rotation(t, idempotencyPostgres(t), "postgres")
}
func TestM303PostgresConcurrentBuildsAndNewerSnapshots(t *testing.T) {
	c := idempotencyPostgres(t)
	f := m303Repository(t, c, "postgres")
	ctx := t.Context()
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	first := f.next(t)
	in := f.input(t, first)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() { <-start; _, e := f.r.Build(ctx, first, in); results <- e })
	}
	close(start)
	workers.Wait()
	close(results)
	for e := range results {
		require.NoError(t, e)
	}
	require.Equal(t, 1, c.NodeConfigVersion.Query().CountX(ctx))
	require.NoError(t, f.r.System.FinishTask(ctx, first, f.f.now, nil, ""))
	// Two independently merged jobs may be executed in reverse order; the old one cannot overwrite the snapshot or allocate a version.
	f.edit(t, "TEST ONLY old queued edit")
	old := f.next(t)
	oldInput := f.input(t, old)
	f.edit(t, "TEST ONLY newest queued edit")
	newer := f.next(t)
	newInput := f.input(t, newer)
	_, e := f.r.Build(ctx, newer, newInput)
	require.NoError(t, e)
	_, e = f.r.Build(ctx, old, oldInput)
	require.NoError(t, e)
	s, e := c.ConfigState.Query().Where(configstate.NodeIDEQ(f.id)).Only(ctx)
	require.NoError(t, e)
	require.Equal(t, uint64(2), s.DesiredVersion)
	require.Equal(t, newInput.Generation, s.BuiltGeneration)
}
func TestM303PostgresBlobRotationCASAndLegacyRedisScope(t *testing.T) {
	c := idempotencyPostgres(t)
	ctx := context.Background()
	old, both, current := m208Keys(t)
	sha := strings.Repeat("c", 64)
	seal := func(keys biz.SecretStore, value string) string {
		v, e := keys.Seal(biz.ConfigBlobAAD(sha), []byte(value))
		require.NoError(t, e)
		return v
	}
	require.NoError(t, c.ConfigBlob.Create().SetID(sha).SetSize(1).SetContentCiphertext(seal(old, "TEST ONLY before CAS")).Exec(ctx))
	require.NoError(t, c.SecretRotation.Create().SetID(1).SetTargetKeyID(both.ActiveKeyID()).SetScope(10).Exec(ctx))
	repo := NewSecretRotationRepo(c, nil, "postgres")
	replacement := seal(current, "TEST ONLY concurrent replacement")
	_, e := repo.Batch(ctx, both.ActiveKeyID(), 1, func(row biz.SecretRecord) (string, error) {
		_, e := c.ExecContext(ctx, "UPDATE cdn_config_blob SET content_ciphertext=$1 WHERE sha256=$2", replacement, sha)
		require.NoError(t, e)
		return seal(current, "TEST ONLY stale transform"), nil
	})
	require.Error(t, e)
	require.Contains(t, e.Error(), "CAS_CONFLICT")
	require.True(t, c.ConfigBlob.GetX(ctx, sha).ContentCiphertext == replacement)
	progress, e := repo.Status(ctx)
	require.NoError(t, e)
	require.Empty(t, progress.CursorKey, "failed CAS does not advance the cursor")
	require.NoError(t, c.SecretRotation.UpdateOneID(1).SetScope(7).SetCursor(0).SetCursorKey("").SetStatus(secretrotation.StatusRUNNING).Exec(ctx))
	progress, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 1)
	require.NoError(t, e)
	require.Equal(t, uint32(8), progress.Scope, "persisted scope 7 remains Redis across upgrades")
}
