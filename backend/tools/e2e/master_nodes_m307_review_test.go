//go:build integration && m307_review

package main

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/app/admin/service/migrations"
	keycrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/migrate"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

// M3-07: one-time preparation of the explicitly isolated clone, never reseeding approved identities.
func TestM307PrepareRetainedUIClone(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("CDN_M307_DEPENDENCIES"))
	require.NoError(t, err)
	var private struct {
		DSN       string `json:"ui_dsn"`
		Directory string `json:"ui_directory"`
	}
	require.NoError(t, json.Unmarshal(raw, &private))
	clear(raw)
	parsed, err := url.Parse(private.DSN)
	require.NoError(t, err)
	require.Equal(t, "/cdn_go_m307_ui", parsed.Path, "only the isolated M3-07 UI clone may be prepared")
	require.True(t, strings.HasSuffix(filepath.Clean(private.Directory), string(filepath.Separator)+"M3-07-final"+string(filepath.Separator)+"ui"))
	db, err := sql.Open("pgx", private.DSN)
	require.NoError(t, err)
	defer db.Close()
	ctx := t.Context()
	var seeded int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_node WHERE id IN (9007199254742193,9007199254742194,9007199254742195)").Scan(&seeded))
	require.Zero(t, seeded, "this clone has already been prepared; original identities must not be overwritten")
	var before string
	const originalAgents = `SELECT md5(COALESCE(string_agg(row_to_json(t)::text,'' ORDER BY id),'')) FROM cdn_node_agent t WHERE node_id NOT IN (9007199254742193,9007199254742194,9007199254742195)`
	require.NoError(t, db.QueryRowContext(ctx, originalAgents).Scan(&before))
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	keys, err := keycrypto.LoadKeyringFile(filepath.Join(private.Directory, "master-test-only-keys.json"))
	require.NoError(t, err)
	fixture := &fixture{temp: private.Directory, masterSecrets: keys}
	require.NoError(t, fixture.seedM307Node(ctx, private.DSN))
	var after string
	require.NoError(t, db.QueryRowContext(ctx, originalAgents).Scan(&after))
	require.Equal(t, before, after)
	var installed int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_schema_migrations").Scan(&installed))
	require.Equal(t, 13, installed)
	metadata, err := os.Stat(filepath.Join(private.Directory, "test-only-m307-ui.json"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), metadata.Mode().Perm())
	t.Log("M3-07 UI clone migrated through 0013, original Agent identity/ciphertext preserved; 3 isolated UI nodes and explicit mapping metadata ready")
}
