//go:build integration

package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"database/sql"
	"encoding/json"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// M3-09 / R-CFG-01: actual PostgreSQL locks serialize both revision and outbox.
func TestM309PostgresScopedAndConcurrentUpdates(t *testing.T) {
	var c *ent.Client
	manifest := os.Getenv("CDN_M309_DEPENDENCIES")
	root := ""
	if manifest == "" {
		c = idempotencyPostgres(t)
	} else {
		raw, e := os.ReadFile(manifest)
		require.NoError(t, e)
		var deps struct {
			DSN string `json:"dsn"`
		}
		require.NoError(t, json.Unmarshal(raw, &deps))
		db, e := sql.Open("pgx", deps.DSN)
		require.NoError(t, e)
		runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
		require.NoError(t, e)
		require.NoError(t, runner.Apply(t.Context(), db))
		c = ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
		t.Cleanup(func() { require.NoError(t, c.Close()) })
		root = filepath.Dir(manifest)
		if _, e = os.Stat(filepath.Join(root, "CORE_SUCCESS")); e == nil {
			require.Equal(t, 1, c.Node.Query().CountX(t.Context()))
			require.Equal(t, 3, c.ResourceLimit.Query().CountX(t.Context()))
			t.Log("M3-09 retained core rows verified without replay")
			return
		}
	}
	runM309Scoped(t, c, "postgres")
	r := NewNodeRepo(c, "postgres", nil)
	ctx := t.Context()
	before, e := r.GetScoped(ctx, &pb.GetScopedSettingRequest{Category: "RESOURCE", Scope: "AREA", ScopeId: 2})
	require.NoError(t, e)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		wg.Go(func() {
			<-start
			_, e := r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "RESOURCE", Scope: "AREA", ScopeId: 2, Revision: before.Revision, ValuesJson: `{"site":{"daily_log_downloads":3}}`, UpdateMask: m301Mask("values_json")}, 1)
			results <- e
		})
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		}
	}
	require.Equal(t, 1, success)
	if root != "" {
		require.NoError(t, os.WriteFile(filepath.Join(root, "CORE_SUCCESS"), []byte("M3-09 PostgreSQL overrides, aliases, movement, outbox rollback and concurrent revision passed\n"), 0600))
	}
}
