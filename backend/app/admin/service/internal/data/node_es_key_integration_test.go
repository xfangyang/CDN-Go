//go:build integration

package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeeskey"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

type m307LostRealES struct {
	*esx.Client
	lost bool
}

func (f *m307LostRealES) CreateNodeKey(ctx context.Context, name string) (*esx.NodeKey, error) {
	key, e := f.Client.CreateNodeKey(ctx, name)
	if e == nil && f.lost {
		f.lost = false
		key.APIKey = ""
		return nil, fmt.Errorf("TEST_ONLY_ES_CREATE_COMMITTED_RESPONSE_LOST")
	}
	return key, e
}

func TestM307RetainedPostgresESKeyLifecycle(t *testing.T) {
	depsPath, esPath := os.Getenv("CDN_M307_DEPENDENCIES"), os.Getenv("CDN_M307_ES_CONFIG")
	if depsPath == "" || esPath == "" {
		t.Skip("explicit isolated M3-07 PG/ES configuration is required")
	}
	var deps struct {
		DSN string `json:"keys_dsn"`
	}
	var config struct {
		URL      string `json:"url"`
		CA       string `json:"ca_file"`
		Username string `json:"username"`
		Password string `json:"master_password"`
	}
	for path, target := range map[string]any{depsPath: &deps, esPath: &config} {
		raw, e := os.ReadFile(path)
		require.NoError(t, e)
		require.NoError(t, json.Unmarshal(raw, target))
		clear(raw)
	}
	require.NotEmpty(t, deps.DSN)
	db, e := sql.Open("pgx", deps.DSN)
	require.NoError(t, e)
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	ctx := enttest.NewSystemViewerCtx(t.Context())
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	es, e := esx.New(esx.Config{URL: config.URL, CAFile: config.CA, Username: config.Username, Password: config.Password})
	require.NoError(t, e)
	t.Cleanup(es.Close)
	old, both, current := m208Keys(t)
	store := NewNodeRepo(c, "postgres", nil)
	now := time.Now().UTC()
	store.Now = func() time.Time { return now }
	r := NewNodeESKeyRepo(store, old, &m307LostRealES{Client: es, lost: true})
	marker := filepath.Join(filepath.Dir(depsPath), "KEYS_SUCCESS")
	if _, e = os.Stat(marker); os.IsNotExist(e) {
		require.Zero(t, c.Node.Query().CountX(ctx), "never reseed a retained/failed candidate")
		n := c.Node.Create().SetAreaID(1).SetMainIP("192.0.2.177").SetStatus(node.StatusENABLED).SaveX(ctx)
		op, job := m307KeyOperation(t, c, old, n, nodelifecycleoperation.ActionINITIALIZE, "ENSURE_KEY", now)
		jobCtx := WithNodeESKeyJob(ctx, job)
		require.ErrorContains(t, r.Ensure(jobCtx, n.ID, op.ID), "RESPONSE_LOST")
		pending := c.NodeESKey.Query().OnlyX(ctx)
		require.Equal(t, nodeeskey.StatusCREATING, pending.Status)
		require.Nil(t, pending.CredentialCiphertext)
		r = NewNodeESKeyRepo(store, old, es)
		require.NoError(t, r.Ensure(jobCtx, n.ID, op.ID))
		first, e := r.Credential(ctx, n.ID)
		require.NoError(t, e)
		require.NoError(t, r.Ensure(jobCtx, n.ID, op.ID))
		require.Equal(t, 1, c.NodeESKey.Query().CountX(ctx))
		require.NoError(t, c.NodeLifecycleOperation.UpdateOne(op).SetStatus(nodelifecycleoperation.StatusDONE).Exec(ctx))
		require.NoError(t, c.Outbox.UpdateOneID(job.ID).SetStatus(outbox.StatusSUCCEEDED).Exec(ctx))
		stop, stopJob := m307KeyOperation(t, c, old, n, nodelifecycleoperation.ActionDISABLE, "REVOKE_KEYS", now)
		require.NoError(t, c.Node.UpdateOneID(n.ID).SetStatus(node.StatusDISABLED).Exec(ctx))
		require.NoError(t, r.Revoke(WithNodeESKeyJob(ctx, stopJob), n.ID))
		require.NoError(t, c.NodeLifecycleOperation.UpdateOne(stop).SetStatus(nodelifecycleoperation.StatusDONE).Exec(ctx))
		require.NoError(t, c.Outbox.UpdateOneID(stopJob.ID).SetStatus(outbox.StatusSUCCEEDED).Exec(ctx))
		require.NoError(t, c.Node.UpdateOneID(n.ID).SetStatus(node.StatusENABLED).Exec(ctx))
		resume, resumeJob := m307KeyOperation(t, c, old, n, nodelifecycleoperation.ActionENABLE, "ENSURE_KEY", now)
		require.NoError(t, r.Ensure(WithNodeESKeyJob(ctx, resumeJob), n.ID, resume.ID))
		second, e := r.Credential(ctx, n.ID)
		require.NoError(t, e)
		require.Equal(t, uint64(2), second.Generation)
		require.NotEqual(t, first.KeyId, second.KeyId)
		require.NoError(t, c.NodeLifecycleOperation.UpdateOne(resume).SetStatus(nodelifecycleoperation.StatusDONE).Exec(ctx))
		require.NoError(t, c.Outbox.UpdateOneID(resumeJob.ID).SetStatus(outbox.StatusSUCCEEDED).Exec(ctx))
		rotation := NewSecretRotationRepo(c, nil, "postgres")
		require.NoError(t, rotation.ValidateStoredSecrets(ctx, old))
		progress, e := (biz.SecretRotationUsecase{Repository: rotation, Keys: both}).Reencrypt(ctx, 1, 0)
		require.NoError(t, e)
		require.True(t, progress.Complete)
		require.NoError(t, rotation.ValidateStoredSecrets(ctx, current))
		require.Error(t, rotation.ValidateStoredSecrets(ctx, old))
	} else {
		require.NoError(t, e)
		t.Log("reusing original PostgreSQL ES-key ciphertext and original ES keys without seeding or issuing")
	}
	rows := c.NodeESKey.Query().Order(ent.Asc(nodeeskey.FieldGeneration)).AllX(ctx)
	require.Len(t, rows, 2)
	require.Equal(t, nodeeskey.StatusREVOKED, rows[0].Status)
	require.Equal(t, nodeeskey.StatusACTIVE, rows[1].Status)
	for i, row := range rows {
		raw, e := current.Open(NodeESKeyAAD(row.NodeID, row.Generation), *row.CredentialCiphertext)
		require.NoError(t, e)
		var key esx.NodeKey
		require.NoError(t, json.Unmarshal(raw, &key))
		clear(raw)
		if strings.Contains(*row.CredentialCiphertext, key.APIKey) {
			t.Fatal("ES API key appeared in the encrypted storage envelope")
		}
		req, e := http.NewRequestWithContext(ctx, "GET", config.URL+"/", bytes.NewReader(nil))
		require.NoError(t, e)
		req.Header.Set("Authorization", "ApiKey "+base64.StdEncoding.EncodeToString([]byte(key.ID+":"+key.APIKey)))
		response, e := es.HTTP.Do(req)
		require.NoError(t, e)
		require.NoError(t, response.Body.Close())
		expected := 401
		if i == 1 {
			expected = 200
		}
		require.Equal(t, expected, response.StatusCode)
	}
	r = NewNodeESKeyRepo(store, current, es)
	before := c.NodeESKey.Query().CountX(ctx)
	value, e := r.Credential(ctx, rows[1].NodeID)
	require.NoError(t, e)
	require.Equal(t, uint64(2), value.Generation)
	require.Equal(t, before, c.NodeESKey.Query().CountX(ctx))
	require.NoError(t, os.WriteFile(marker, []byte("M3-07 retained PostgreSQL/ES key dataset\n"), 0600))
	t.Log("real PG durable intent/lost ES response/reopen/revoke/new generation/keyring rotation/original ciphertext reuse passed")
}
