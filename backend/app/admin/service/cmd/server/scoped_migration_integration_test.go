//go:build integration

package main

import (
	atlas "ariga.io/atlas/sql/migrate"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"context"
	"database/sql"
	"github.com/stretchr/testify/require"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// U-048 / M3-09: invalid legacy values reject the entire migration without coercion.
func TestM309PostgresLegacyMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	address := m208Container(t, ctx, "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24", "5432", []string{"--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_DB=test_only_m309", "-e", "POSTGRES_USER=test_only_m309", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M309-migration-password"}, nil)
	db, e := sql.Open("pgx", "postgres://test_only_m309:TEST-ONLY-M309-migration-password@"+address+"/test_only_m309?sslmode=disable")
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 50*time.Millisecond)
	prior := fstest.MapFS{}
	files := []atlas.File{}
	entries, e := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, e)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || entry.Name() >= "0015_" {
			continue
		}
		raw, e := migrations.Files.ReadFile(entry.Name())
		require.NoError(t, e)
		prior[entry.Name()] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(entry.Name(), raw))
	}
	hashes, e := atlas.NewHashFile(files)
	require.NoError(t, e)
	raw, e := hashes.MarshalText()
	require.NoError(t, e)
	prior["atlas.sum"] = &fstest.MapFile{Data: raw}
	old, e := migrate.New(prior, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, old.Apply(ctx, db))
	_, e = db.ExecContext(ctx, `INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(1,'TEST ONLY M309 migration',true,80,0,1,now(),now()); INSERT INTO cdn_node(id,name,area_id,main_ip,status,created_at,updated_at) VALUES(1,'TEST ONLY invalid',1,'192.0.2.9','PENDING_INIT',now(),now()),(2,'TEST ONLY valid',1,'192.0.2.10','PENDING_INIT',now(),now()); UPDATE cdn_node SET log_dir='/var/log/test',cache_max_size=1048576 WHERE id=2`)
	require.NoError(t, e)
	current, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	for _, bad := range []struct {
		path string
		size int64
	}{{"/var/cache/test", 0}, {"/var/cache/test", 1048577}, {"/var/cache/test", 1099512676352}, {"/", 1048576}, {"/var//cache", 1048576}, {"/var/../cache", 1048576}, {"/var/cache/", 1048576}, {"/var/cache;bad", 1048576}, {"/var/中文", 1048576}} {
		_, e = db.ExecContext(ctx, `UPDATE cdn_node SET cache_dir=$1,cache_max_size=$2 WHERE id=1`, bad.path, bad.size)
		require.NoError(t, e)
		require.ErrorContains(t, current.Apply(ctx, db), "M309_NODE_SETTINGS_INVALID")
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM cdn_schema_migrations`).Scan(&count))
		require.Equal(t, 14, count)
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx, `SELECT to_regclass('public.cdn_scoped_setting') IS NOT NULL`).Scan(&exists))
		require.False(t, exists)
	}
	_, e = db.ExecContext(ctx, `UPDATE cdn_node SET cache_dir='',log_dir='',cache_max_size=NULL WHERE id=1`)
	require.NoError(t, e)
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	var value string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT values_json::text FROM cdn_scoped_setting WHERE scope='NODE' AND scope_id=2`).Scan(&value))
	require.JSONEq(t, `{"log_dir":"/var/log/test","proxy_cache_max_size":1048576}`, value)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM cdn_scoped_setting`).Scan(&count))
	require.Equal(t, 1, count)
	var empty bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT cache_dir IS NULL AND log_dir IS NULL AND cache_max_size IS NULL FROM cdn_node WHERE id=1`).Scan(&empty))
	require.True(t, empty)
	require.NoError(t, current.Apply(ctx, db))
}
