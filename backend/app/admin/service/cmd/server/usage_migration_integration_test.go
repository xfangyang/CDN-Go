//go:build integration && m306_review

package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"github.com/stretchr/testify/require"
)

// M3-06: upgrade a read-only clone of the approved 0011 database. Its identities,
// encrypted blobs, applied versions and row counts must survive exactly.
func TestM306UpgradeCompositeUsageAndConstraints(t *testing.T) {
	raw, e := os.ReadFile(os.Getenv("CDN_M306_DEPENDENCIES"))
	require.NoError(t, e)
	var private struct {
		DSN string `json:"upgrade_dsn"`
	}
	require.NoError(t, json.Unmarshal(raw, &private))
	db, e := sql.Open("pgx", private.DSN)
	require.NoError(t, e)
	defer db.Close()
	ctx := t.Context()
	var before string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT md5(COALESCE(string_agg(row_to_json(t)::text,'' ORDER BY id),'')) FROM cdn_node_agent t`).Scan(&before))
	var versions, blobs int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_node_config_version").Scan(&versions))
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_config_blob").Scan(&blobs))
	var installed int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_schema_migrations").Scan(&installed))
	require.Equal(t, 11, installed)
	sqlText, e := migrations.Files.ReadFile("0012_m3_06_telemetry.sql")
	require.NoError(t, e)
	tx, e := db.BeginTx(ctx, nil)
	require.NoError(t, e)
	_, e = tx.ExecContext(ctx, string(sqlText))
	require.NoError(t, e)
	require.NoError(t, tx.Rollback())
	var absent bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_usage_minute') IS NULL").Scan(&absent))
	require.True(t, absent, "rollback must remove both newly created tables")
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	var after string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT md5(COALESCE(string_agg(row_to_json(t)::text,'' ORDER BY id),'')) FROM cdn_node_agent t`).Scan(&after))
	require.Equal(t, before, after)
	var got int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_node_config_version").Scan(&got))
	require.Equal(t, versions, got)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_config_blob").Scan(&got))
	require.Equal(t, blobs, got)
	var pk string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='cdn_usage_minute'::regclass AND contype='p'`).Scan(&pk))
	require.Equal(t, "PRIMARY KEY (node_id, resource_type, resource_id, minute)", pk)
	minute := time.Now().UTC().Truncate(time.Minute).Add(-time.Minute)
	for _, item := range []struct {
		name, columns string
		values        []any
	}{
		{"negative", "node_id,resource_type,resource_id,minute,requests", []any{1, "site", 1, minute, -1}},
		{"unaligned", "node_id,resource_type,resource_id,minute,requests", []any{1, "site", 1, minute.Add(time.Second), 1}},
		{"invalid-kind", "node_id,resource_type,resource_id,minute,requests", []any{1, "node", 1, minute, 1}},
		{"billable-too-large", "node_id,resource_type,resource_id,minute,body_bytes_out,bytes_out", []any{1, "site", 1, minute, 10, 9}},
		{"stream-http", "node_id,resource_type,resource_id,minute,requests,status_2xx", []any{1, "stream", 1, minute, 1, 1}},
	} {
		t.Run(item.name, func(t *testing.T) {
			tx, e := db.BeginTx(ctx, nil)
			require.NoError(t, e)
			marks := "$1,$2,$3,$4,$5"
			if len(item.values) == 6 {
				marks += ",$6"
			}
			_, e = tx.ExecContext(ctx, "INSERT INTO cdn_usage_minute ("+item.columns+") VALUES ("+marks+")", item.values...)
			require.Error(t, e)
			require.NoError(t, tx.Rollback())
		})
	}
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_usage_minute").Scan(&got))
	require.Zero(t, got)
	t.Log("0011 approved-data clone -> 0012: identity/ciphertext/version/blob preservation, actual composite PK, transactional DDL rollback and five constraints passed")
}
