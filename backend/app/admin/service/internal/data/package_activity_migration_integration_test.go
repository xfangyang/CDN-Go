//go:build integration

package data

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"
)

func TestM509PostgresPackageActivityMigration_U082(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	const version = "0031_node_package_activity.sql"
	const failure = "0032_test_failure.sql"
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	files := fstest.MapFS{}
	var atlasFiles []atlas.File
	add := func(name string, raw []byte) {
		files[name] = &fstest.MapFile{Data: raw}
		atlasFiles = append(atlasFiles, atlas.NewLocalFile(name, raw))
	}
	runner := func() *migrate.Runner {
		sum, hashErr := atlas.NewHashFile(atlasFiles)
		require.NoError(t, hashErr)
		raw, hashErr := sum.MarshalText()
		require.NoError(t, hashErr)
		files["atlas.sum"] = &fstest.MapFile{Data: raw}
		result, openErr := migrate.New(files, migrate.Options{Service: migrate.Master})
		require.NoError(t, openErr)
		return result
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= version {
			continue
		}
		raw, readErr := migrations.Files.ReadFile(name)
		require.NoError(t, readErr)
		add(name, raw)
	}
	require.NoError(t, runner().Apply(ctx, db))
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_receivable
		(user_id, amount, due_at, source, remark, created_by, created_at, updated_at)
		VALUES (42, 1.000001, now(), 'MANUAL', 'TEST ONLY M509 prior row', 1, now(), now())`)
	require.NoError(t, err)

	raw, err := migrations.Files.ReadFile(version)
	require.NoError(t, err)
	add(version, raw)
	add(failure, []byte("SELECT 1 / 0;\n"))
	require.ErrorContains(t, runner().Apply(ctx, db), failure)
	var missing bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_node_package_activity') IS NULL").Scan(&missing))
	require.True(t, missing)

	current, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	var preserved int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_receivable WHERE user_id=42 AND amount=1.000001").Scan(&preserved))
	require.Equal(t, 1, preserved)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_node_package_activity
		(node_id, config_version, config_sha256, connections, traffic_minutes)
		VALUES (1, 1, repeat('a', 64), '{}', '{"7":{"1800":0}}')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_node_package_activity
		(node_id, config_version, config_sha256, connections, traffic_minutes)
		VALUES (2, 0, repeat('a', 64), '{}', '{}')`)
	require.ErrorContains(t, err, "cdn_node_package_activity_identity")
}
