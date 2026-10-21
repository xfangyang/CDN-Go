package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestM301NodeAgentIdentityAndKeyRotation_U030(t *testing.T) {
	runM301NodeSecret(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM301NodeSecret(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := t.Context()
	old, both, current := m208Keys(t)
	plain := []byte("TEST ONLY M301 node HMAC key")
	sealed, err := old.Seal(biz.NodeAgentCredentialAAD(42), plain)
	require.NoError(t, err)
	a, err := c.NodeAgent.Create().SetNodeID(42).SetInstallationID("TEST-ONLY-installation").SetRegistrationRequestID("TEST-ONLY-request").SetCredentialHash(biz.InstallTokenHash(string(plain))).SetCredentialCiphertext(sealed).Save(ctx)
	require.NoError(t, err)
	for _, change := range []string{"node", "installation", "request"} {
		b := c.NodeAgent.Create().SetNodeID(43).SetInstallationID("TEST-ONLY-other-installation").SetRegistrationRequestID("TEST-ONLY-other-request").SetCredentialHash("TEST ONLY hash").SetCredentialCiphertext("TEST ONLY invalid")
		switch change {
		case "node":
			b.SetNodeID(42)
		case "installation":
			b.SetInstallationID(a.InstallationID)
		case "request":
			b.SetRegistrationRequestID(a.RegistrationRequestID)
		}
		require.Error(t, b.Exec(ctx))
	}
	repo := NewSecretRotationRepo(c, nil, driver)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, old))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current))
	// An M2-08 process could persist Redis scope 7 with a nonzero scan cursor.
	require.NoError(t, c.SecretRotation.Create().SetID(1).SetTargetKeyID(both.ActiveKeyID()).SetScope(7).SetCursor(9007199254740993).Exec(ctx))
	progress, err := (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 0)
	require.NoError(t, err)
	require.True(t, progress.Complete)
	require.Equal(t, uint64(1), progress.Rewritten)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
	saved, err := c.NodeAgent.Get(ctx, a.ID)
	require.NoError(t, err)
	decrypted, err := current.Open(biz.NodeAgentCredentialAAD(42), saved.CredentialCiphertext)
	require.NoError(t, err)
	require.Equal(t, plain, decrypted)
	clear(decrypted)
	require.NoError(t, c.NodeAgent.UpdateOne(saved).SetNodeID(44).Exec(ctx))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current), "node AAD prevents ciphertext transplantation")
}
