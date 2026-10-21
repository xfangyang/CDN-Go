//go:build integration

package main

import (
	atlas "ariga.io/atlas/sql/migrate"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/agentproto"
	appcrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/migrate"
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestM303PostgresUpgradeFromM302PreservesIdentityAndRotationCursor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	address := m208Container(t, ctx, "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24", "5432", []string{"--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_DB=test_only_m303", "-e", "POSTGRES_USER=test_only_m303", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M303-migration-password"}, nil)
	db, err := sql.Open("pgx", "postgres://test_only_m303:TEST-ONLY-M303-migration-password@"+address+"/test_only_m303?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 50*time.Millisecond)
	prior := fstest.MapFS{}
	files := []atlas.File{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || entry.Name() >= "0011_" {
			continue
		}
		raw, err := migrations.Files.ReadFile(entry.Name())
		require.NoError(t, err)
		prior[entry.Name()] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(entry.Name(), raw))
	}
	hashes, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := hashes.MarshalText()
	require.NoError(t, err)
	prior["atlas.sum"] = &fstest.MapFile{Data: raw}
	old, err := migrate.New(prior, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, old.Apply(ctx, db))
	keys, err := appcrypto.NewKeyring("test-only", map[string][]byte{"test-only": []byte("fake-test-key-000000000000000000")})
	require.NoError(t, err)
	credential := []byte(strings.Repeat("T", 32))
	sealed, err := keys.Seal(biz.NodeAgentCredentialAAD(1), credential)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(1,'TEST ONLY old M301 area',true,80,0,1,now(),now())`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_node(id,name,area_id,main_ip,status,created_at,updated_at) VALUES(1,'TEST ONLY old M301 node',1,'192.0.2.30','PENDING_INIT',now(),now())`)
	require.NoError(t, err)
	installation, request := uuid.NewString(), uuid.NewString()
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_node_agent(id,node_id,installation_id,registration_request_id,credential_hash,credential_ciphertext,created_at,updated_at) VALUES(1,1,$1,$2,$3,$4,now(),now())`, installation, request, agentproto.CredentialHash(credential), sealed)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_secret_rotation(id,target_key_id,scope,cursor,scanned,rewritten,verifying,status,revision,created_at,updated_at) VALUES(1,'test-only',7,42,2,1,false,'RUNNING',3,now(),now())`)
	require.NoError(t, err)
	current, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.ErrorIs(t, current.Check(ctx, db), migrate.ErrPending)
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	driver := entsql.OpenDB(dialect.Postgres, db)
	client := ent.NewClient(ent.Driver(driver))
	row, err := client.NodeAgent.Get(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, installation, row.InstallationID)
	require.Equal(t, request, row.RegistrationRequestID)
	require.True(t, sealed == row.CredentialCiphertext)
	require.Empty(t, row.SupportedSchemaVersions)
	require.Nil(t, row.CredentialRevokedAt)
	require.Nil(t, row.Metrics)
	require.Zero(t, row.ReportedAppliedVersion)
	require.NoError(t, data.NewSecretRotationRepo(client, nil, "postgres").ValidateStoredSecrets(ctx, keys))
	progress, err := data.NewSecretRotationRepo(client, nil, "postgres").Status(ctx)
	require.NoError(t, err)
	require.Equal(t, uint32(7), progress.Scope)
	require.Equal(t, uint64(42), progress.Cursor)
	require.Empty(t, progress.CursorKey)
	require.Zero(t, client.ConfigBlob.Query().CountX(ctx))
	require.Zero(t, client.ConfigState.Query().CountX(ctx))
	require.Zero(t, client.NodeConfigVersion.Query().CountX(ctx))
	require.Zero(t, client.ChangeOutbox.Query().CountX(ctx))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_schema_migrations").Scan(&count))
	require.Equal(t, 11, count)
}
