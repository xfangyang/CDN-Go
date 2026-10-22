//go:build integration

package data

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/esfirewall"
	"cdn-go/pkg/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

// M3-07 / §11.1: read the final real registration rows without reseeding or
// changing host rules; the isolated process is a protocol fixture, not a driver.
func TestM307RetainedPostgresFirewallProjection(t *testing.T) {
	path := os.Getenv("CDN_M307_DEPENDENCIES")
	if path == "" {
		t.Skip("explicit retained M3-07 PostgreSQL fixture is required")
	}
	raw, e := os.ReadFile(path)
	require.NoError(t, e)
	var config struct {
		DSN   string `json:"dsn"`
		UIDSN string `json:"ui_dsn"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	if config.UIDSN != "" {
		config.DSN = config.UIDSN
	}
	require.NotEmpty(t, config.DSN)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	ctx := enttest.NewSystemViewerCtx(t.Context())
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Check(ctx, db))
	tx, e := c.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	require.NoError(t, e)
	rolledBack := false
	defer func() {
		if !rolledBack {
			require.NoError(t, tx.Rollback())
		}
	}()
	count := tx.NodeAgent.Query().CountX(ctx)
	require.Positive(t, count, "actual persisted registrations are required")
	r := NewNodeESFirewallRepo(NewNodeRepo(c, "postgres", nil), nil, esfirewall.Config{Mode: esfirewall.Managed, MasterIPs: []string{"127.0.0.1", "::1"}})
	desired, e := r.desired(ctx, tx.Client())
	require.NoError(t, e)
	rows, e := tx.Client().QueryContext(ctx, `SELECT n.main_ip,'main' FROM cdn_node n JOIN cdn_node_agent a ON a.node_id=n.id WHERE n.deleted_at IS NULL AND a.credential_revoked_at IS NULL UNION SELECT i.ip,'additional' FROM cdn_node_ip i JOIN cdn_node n ON n.id=i.node_id JOIN cdn_node_agent a ON a.node_id=n.id WHERE n.deleted_at IS NULL AND a.credential_revoked_at IS NULL`)
	require.NoError(t, e)
	ips := []string{"127.0.0.1", "::1"}
	var mains, additional int
	for rows.Next() {
		var value, kind string
		require.NoError(t, rows.Scan(&value, &kind))
		ips = append(ips, value)
		if kind == "main" {
			mains++
		} else {
			additional++
		}
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Positive(t, mains, "nonempty live registered main IPs must be projected")
	require.Positive(t, additional, "nonempty live registered additional IPs must be projected")
	expected, e := esfirewall.NewDesired(ips)
	require.NoError(t, e)
	require.Equal(t, expected.SHA256, desired.SHA256, "real Ent projection must match the independent SQL registration/IP join")
	require.NoError(t, tx.Rollback())
	rolledBack = true
	root := filepath.Join(filepath.Dir(path), "firewall")
	require.NoError(t, os.MkdirAll(root, 0700))
	root, e = filepath.EvalSymlinks(root)
	require.NoError(t, e)
	driver, snapshot := filepath.Join(root, "TEST_ONLY_PROTOCOL_ADAPTER"), filepath.Join(root, "projection.json")
	if _, e = os.Stat(snapshot); os.IsNotExist(e) {
		raw, e = json.Marshal(struct {
			esfirewall.Desired
			Readback bool `json:"readback"`
		}{desired, true})
		require.NoError(t, e)
		require.NoError(t, os.WriteFile(snapshot, raw, 0600))
		require.NoError(t, os.WriteFile(driver, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '"+string(raw)+"'\n"), 0700))
	} else {
		require.NoError(t, e)
		t.Log("reusing the original canonical PG projection and original isolated protocol adapter")
	}
	require.NoError(t, (esfirewall.Driver{Path: driver}).Apply(ctx, desired))
	t.Log("real retained PostgreSQL registration/IP projection matches independent SQL and isolated process readback; no host firewall rules changed")
}
