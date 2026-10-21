package data

import (
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
)

// R-AGENT-03: task result secrets take part in startup validation and resumable key rotation.
func TestM302NodeTaskResultsRotateAndRejectTransplantation(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, current := m208Keys(t)
	plain := []byte("TEST ONLY M302 private result")
	sealed, err := old.Seal(nodeTaskResultAAD(42, 100), plain)
	require.NoError(t, err)
	require.NoError(t, c.NodeTask.Create().SetID(100).SetOutboxID(100).SetNodeID(42).SetType("PURGE_URL").SetResultCiphertext(sealed).Exec(ctx))
	repo := NewSecretRotationRepo(c, nil, "sqlite3")
	require.NoError(t, repo.ValidateStoredSecrets(ctx, old))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current))
	progress, err := (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 0)
	require.NoError(t, err)
	require.True(t, progress.Complete)
	require.Equal(t, uint64(1), progress.Rewritten)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
	saved, err := c.NodeTask.Get(ctx, 100)
	require.NoError(t, err)
	opened, err := current.Open(nodeTaskResultAAD(42, 100), saved.ResultCiphertext)
	require.NoError(t, err)
	require.True(t, string(opened) == string(plain))
	clear(opened)
	require.NoError(t, c.NodeTask.UpdateOneID(100).SetNodeID(43).Exec(ctx))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current), "result ciphertext is bound to both node and task")
}
