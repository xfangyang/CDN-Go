package data

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/monitorproto"
	"github.com/stretchr/testify/require"
)

func m405SecretScope(t *testing.T) (secretScope, uint32) {
	t.Helper()
	for index, scope := range masterSecretScopes {
		if scope.name == "monitor_point" {
			persisted := uint32(index)
			if persisted >= 7 {
				persisted++
			}
			return scope, persisted
		}
	}
	t.Fatal("monitor_point must participate in startup validation and key rotation")
	return secretScope{}, 0
}
func m405SecretPoint(ctx context.Context, c *ent.Client, id uint64) *ent.MonitorPointCreate {
	return c.MonitorPoint.Create().SetID(id).SetName(fmt.Sprintf("FAKE M405 secret point %d", id)).SetEnabled(true).SetHeartbeatIntervalSeconds(10).SetPollIntervalSeconds(2).SetRequestTimeoutMs(1000).SetConcurrency(2)
}

// M4-05/R-LIC-05: nullable unregistered rows and soft-deleted history share the same exact point AAD inventory.
func TestM405MonitorSecretRotationAndRestart(t *testing.T) {
	runM405MonitorSecretRotation(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405MonitorSecretRotation(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, current := m208Keys(t)
	first, deletedID, nullableID := uint64(9007199254740993), uint64(9007199254740994), uint64(9007199254740995)
	plain := bytes.Repeat([]byte{'F'}, 32)
	for _, id := range []uint64{first, deletedID} {
		sealed, e := old.Seal(monitorproto.CredentialAAD(id), plain)
		require.NoError(t, e)
		create := m405SecretPoint(ctx, c, id).SetCredentialCiphertext(sealed).SetCredentialHash(monitorproto.CredentialHash(plain))
		if id == deletedID {
			create.SetDeletedAt(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)).SetEnabled(false)
		}
		require.NoError(t, create.Exec(ctx))
	}
	require.NoError(t, m405SecretPoint(ctx, c, nullableID).Exec(ctx))
	repo := NewSecretRotationRepo(c, nil, driver)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, old))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current))
	scope, index := m405SecretScope(t)
	records, e := readSecretBatch(ctx, c, scope, 0, 100)
	require.NoError(t, e)
	require.Len(t, records, 2, "nullable credentials must not be fabricated or counted")
	for i, record := range records {
		require.Equal(t, []uint64{first, deletedID}[i], record.ID)
		require.Equal(t, monitorproto.CredentialAAD(record.ID), record.AAD)
	}
	before := c.MonitorPoint.GetX(ctx, deletedID)
	require.NoError(t, c.SecretRotation.Create().SetID(1).SetTargetKeyID(both.ActiveKeyID()).SetScope(index).Exec(ctx))
	p, e := (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 1)
	require.NoError(t, e)
	require.False(t, p.Complete)
	require.Equal(t, uint64(1), p.Rewritten)
	repo = NewSecretRotationRepo(c, nil, driver)
	persisted, e := repo.Status(ctx)
	require.NoError(t, e)
	require.Equal(t, p, persisted, "restart must resume the original scope/cursor")
	require.Error(t, repo.ValidateStoredSecrets(ctx, current), "deleted point still requires the old key until its own ciphertext is rotated")
	p, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 0)
	require.NoError(t, e)
	require.True(t, p.Complete)
	require.Equal(t, uint64(2), p.Rewritten)
	require.NoError(t, NewSecretRotationRepo(c, nil, driver).ValidateStoredSecrets(ctx, current))
	after := c.MonitorPoint.GetX(ctx, deletedID)
	require.Equal(t, before.DeletedAt, after.DeletedAt)
	require.Equal(t, before.Enabled, after.Enabled)
	require.Equal(t, before.Revision, after.Revision)
	require.Equal(t, before.CredentialHash, after.CredentialHash)
	for _, id := range []uint64{first, deletedID} {
		saved := c.MonitorPoint.GetX(ctx, id)
		require.NotNil(t, saved.CredentialCiphertext)
		require.True(t, current.UsesActiveKey(*saved.CredentialCiphertext))
		decrypted, e := current.Open(monitorproto.CredentialAAD(id), *saved.CredentialCiphertext)
		require.NoError(t, e)
		require.Equal(t, plain, decrypted)
		clear(decrypted)
	}
	require.Nil(t, c.MonitorPoint.GetX(ctx, nullableID).CredentialCiphertext)
	// A later explicit audit includes credentials inserted after a completed rotation.
	lateID := nullableID + 1
	sealed, e := old.Seal(monitorproto.CredentialAAD(lateID), plain)
	require.NoError(t, e)
	require.NoError(t, m405SecretPoint(ctx, c, lateID).SetCredentialCiphertext(sealed).Exec(ctx))
	p, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 100, 0)
	require.NoError(t, e)
	require.True(t, p.Complete)
	require.Equal(t, uint64(1), p.Rewritten)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
}

// M4-05/§10.12: wrong owners/namespaces, unknown kid and damaged ciphertext fail startup without leaking or rewriting secrets.
func TestM405MonitorSecretsFailClosed(t *testing.T) {
	for _, kind := range []string{"plaintext", "unknown_kid", "wrong_point", "node_namespace", "corrupt", "missing_keys"} {
		t.Run(kind, func(t *testing.T) {
			ctx := enttest.NewSystemViewerCtx(t.Context())
			c := enttest.NewEntClientForTest(t).Client()
			old, both, _ := m208Keys(t)
			id := uint64(9007199254740993)
			plain := []byte("FAKE_MONITOR_SECRET_NOT_IN_ERRORS")
			aad := monitorproto.CredentialAAD(id)
			if kind == "wrong_point" {
				aad = monitorproto.CredentialAAD(id + 1)
			}
			if kind == "node_namespace" {
				aad = biz.NodeAgentCredentialAAD(id)
			}
			sealed, e := old.Seal(aad, plain)
			require.NoError(t, e)
			switch kind {
			case "plaintext":
				sealed = string(plain)
			case "unknown_kid":
				sealed = "enc:v1:FAKE_UNKNOWN_KID:FAKE_INVALID_CIPHERTEXT"
			case "corrupt":
				sealed = sealed[:len(sealed)-3]
			}
			require.NoError(t, m405SecretPoint(ctx, c, id).SetDeletedAt(time.Now().UTC()).SetCredentialCiphertext(sealed).Exec(ctx))
			repo := NewSecretRotationRepo(c, nil, "sqlite3")
			var keyring biz.SecretStore = both
			if kind == "missing_keys" {
				keyring = nil
			}
			e = repo.ValidateStoredSecrets(ctx, keyring)
			require.Error(t, e)
			var metadata *biz.SecretMetadataError
			require.True(t, errors.As(e, &metadata))
			require.Equal(t, "monitor_point", metadata.Scope)
			require.Equal(t, id, metadata.ID)
			require.NotContains(t, e.Error(), string(plain))
			require.NotContains(t, e.Error(), sealed)
			if kind != "missing_keys" {
				_, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 100, 0)
				require.Error(t, e)
				require.NotContains(t, e.Error(), string(plain))
				require.Equal(t, sealed, *c.MonitorPoint.GetX(ctx, id).CredentialCiphertext, "invalid material is never guessed or rewritten")
			}
		})
	}
}

// M4-05: a bad row rolls back the same batch's earlier re-encryption and persisted cursor.
func TestM405MonitorSecretBatchRollsBackOnInvalidRow(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, _ := m208Keys(t)
	id := uint64(9007199254740993)
	sealed, e := old.Seal(monitorproto.CredentialAAD(id), []byte("FAKE_MONITOR_GOOD_VALUE"))
	require.NoError(t, e)
	require.NoError(t, m405SecretPoint(ctx, c, id).SetCredentialCiphertext(sealed).Exec(ctx))
	require.NoError(t, m405SecretPoint(ctx, c, id+1).SetCredentialCiphertext("FAKE_FORBIDDEN_PLAINTEXT").Exec(ctx))
	_, scope := m405SecretScope(t)
	require.NoError(t, c.SecretRotation.Create().SetID(1).SetTargetKeyID(both.ActiveKeyID()).SetScope(scope).Exec(ctx))
	repo := NewSecretRotationRepo(c, nil, "sqlite3")
	before, e := repo.Status(ctx)
	require.NoError(t, e)
	_, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 100, 1)
	require.Error(t, e)
	require.Equal(t, sealed, *c.MonitorPoint.GetX(ctx, id).CredentialCiphertext)
	after, e := repo.Status(ctx)
	require.NoError(t, e)
	require.Equal(t, before, after)
}
