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

// U-079 / §17.1: upgrade the real M5-07 schema, preserving existing orders
// through both a rolled-back migration attempt and a successful retry.
func TestM508PostgresReceivableMigrationAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	const version = "0030_receivable.sql"
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	priorFiles := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= version {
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

	const orderNo = "FAKE-M508-PREVIOUS-ORDER"
	_, err = db.ExecContext(ctx, `
		INSERT INTO cdn_order (created_at, updated_at, order_no, user_id, type, status, payment_method,
			original_amount, discount_amount, payable_amount, snapshot_json, paid_at)
		VALUES (now(), now(), $1, 42, 'ADMIN_ASSIGN', 'PAID', 'NONE', 0, 0, 0, '{}', now())`, orderNo)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE INDEX receivable_user_id_id ON cdn_order (id)")
	require.NoError(t, err)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), version)
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var missing bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_receivable') IS NULL").Scan(&missing))
	require.True(t, missing)
	_, err = db.ExecContext(ctx, "DROP INDEX receivable_user_id_id")
	require.NoError(t, err)

	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	var original, receivables, precision, scale int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_order WHERE order_no=$1 AND payable_amount=0", orderNo).Scan(&original))
	require.EqualValues(t, 1, original)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_receivable").Scan(&receivables))
	require.Zero(t, receivables)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT numeric_precision, numeric_scale FROM information_schema.columns
		WHERE table_name='cdn_receivable' AND column_name='amount'`).Scan(&precision, &scale))
	require.EqualValues(t, 20, precision)
	require.EqualValues(t, 6, scale)
}
