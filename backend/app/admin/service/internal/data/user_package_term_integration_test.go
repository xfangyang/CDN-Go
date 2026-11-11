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

// §17.1: 0028 adds the billing terms after the existing orders and leaves no
// partial table or applied revision when a later statement fails.
func TestM506PostgresTermMigrationAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	priorFiles := fstest.MapFS{}
	var files []atlas.File
	const termMigration = "0028_user_package_term.sql"
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= termMigration {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		priorFiles[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	checksum, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := checksum.MarshalText()
	require.NoError(t, err)
	priorFiles["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(priorFiles, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))

	const orderNo = "FAKE-M506-PRIOR-ORDER"
	_, err = db.ExecContext(ctx, `
		INSERT INTO cdn_order (created_at, updated_at, order_no, user_id, type, status, payment_method,
			original_amount, discount_amount, payable_amount, snapshot_json, paid_at)
		VALUES (now(), now(), $1, 42, 'ADMIN_ASSIGN', 'PAID', 'NONE', 0, 0, 0, '{}', now())`, orderNo)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE INDEX userpackageterm_user_package_id_ends_at_id ON cdn_order (id)")
	require.NoError(t, err)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), termMigration)
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var tableMissing bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_user_package_term') IS NULL").Scan(&tableMissing))
	require.True(t, tableMissing)

	_, err = db.ExecContext(ctx, "DROP INDEX userpackageterm_user_package_id_ends_at_id")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_order WHERE order_no=$1 AND payable_amount=0", orderNo).Scan(&count))
	require.Equal(t, 1, count)
	var precision, scale int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT numeric_precision, numeric_scale FROM information_schema.columns
		WHERE table_name='cdn_user_package_term' AND column_name='amount'`).Scan(&precision, &scale))
	require.Equal(t, 20, precision)
	require.Equal(t, 6, scale)
}
