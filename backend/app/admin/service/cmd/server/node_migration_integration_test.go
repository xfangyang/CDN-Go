//go:build integration

package main

import (
	atlas "ariga.io/atlas/sql/migrate"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"context"
	"database/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// M3-01: replay the exact previous commit's eight migrations, retain real data, then upgrade to nine.
func TestM301PostgresUpgradeFromM208PreservesData(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	address := m208Container(t, ctx, "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24", "5432", []string{"--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_DB=test_only_m301", "-e", "POSTGRES_USER=test_only_m301", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M301-database-password"}, nil)
	db, err := sql.Open("pgx", "postgres://test_only_m301:TEST-ONLY-M301-database-password@"+address+"/test_only_m301?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 50*time.Millisecond)
	previous := fstest.MapFS{}
	files := []atlas.File{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || strings.HasPrefix(entry.Name(), "0009_") {
			continue
		}
		raw, e := migrations.Files.ReadFile(entry.Name())
		require.NoError(t, e)
		previous[entry.Name()] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(entry.Name(), raw))
	}
	hashes, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := hashes.MarshalText()
	require.NoError(t, err)
	previous["atlas.sum"] = &fstest.MapFile{Data: raw}
	before, err := migrate.New(previous, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, before.Apply(ctx, db))
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_user_group(name,is_default,remark,revision,created_at,updated_at) VALUES('TEST ONLY M301 retained old data',true,'TEST ONLY before 0009',9,now(),now())`)
	require.NoError(t, err)
	current, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.ErrorIs(t, current.Check(ctx, db), migrate.ErrPending)
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	var revision int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT revision FROM cdn_user_group WHERE name='TEST ONLY M301 retained old data'`).Scan(&revision))
	require.Equal(t, int64(9), revision)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM cdn_schema_migrations`).Scan(&count))
	require.Equal(t, 9, count)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_area(name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES('TEST ONLY invalid port',true,65536,0,1,now(),now())`)
	require.Error(t, err)
	var columnType string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT data_type FROM information_schema.columns WHERE table_name='cdn_node' AND column_name='id'`).Scan(&columnType))
	require.Equal(t, "bigint", columnType)
}
