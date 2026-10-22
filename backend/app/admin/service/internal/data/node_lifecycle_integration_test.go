//go:build integration && m307_review

package data

import (
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"database/sql"
	"encoding/json"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

// M3-07: real PG transactions/constraints and existing task/config state machine.
// Provider ordering is a contract double here; real TLS ES permissions are tested separately.
func TestM307PostgresLifecycle(t *testing.T) {
	file := os.Getenv("CDN_M307_DEPENDENCIES")
	if file == "" {
		t.Skip("CDN_M307_DEPENDENCIES is required for the explicitly retained local dataset")
	}
	raw, e := os.ReadFile(file)
	require.NoError(t, e)
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)

	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	var database string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT current_database()").Scan(&database))
	require.Equal(t, "cdn_go_m307", database, "never mutate a historical approved dataset")
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Check(t.Context(), db))
	var nodes int
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_node").Scan(&nodes))
	require.Zero(t, nodes, "fresh candidate only: successful dataset must be reused without reseeding")
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	runM307Lifecycle(t, c, "postgres")
}

// Reuses the final PG history in place; does not register, seed, migrate or mutate a row.
func TestM307RetainedDatabaseReuse(t *testing.T) {
	file := os.Getenv("CDN_M307_DEPENDENCIES")
	if file == "" {
		t.Skip("CDN_M307_DEPENDENCIES is required")
	}
	raw, e := os.ReadFile(file)
	require.NoError(t, e)
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)

	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	var database string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT current_database()").Scan(&database))
	require.Equal(t, "cdn_go_m307", database, "never mutate a historical approved dataset")
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Check(t.Context(), db))
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	nodes, e := c.Node.Query().All(t.Context())
	require.NoError(t, e)
	require.NotEmpty(t, nodes)
	r := NewNodeLifecycleRepo(NewNodeRepo(c, "postgres", nil), nil, nil, nil)
	for _, n := range nodes {
		if n.LifecycleOperationID == 0 {
			continue
		}
		op, e := r.Get(t.Context(), n.ID)
		require.NoError(t, e)
		require.NotNil(t, op)
		require.Equal(t, "DONE", op.Stage)
		if n.DeletedAt != nil {
			require.Equal(t, "DELETING", string(n.Status))
		}
	}
	var deleted, revoked, versions, operations int
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_node WHERE deleted_at IS NOT NULL").Scan(&deleted))
	require.Positive(t, deleted)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_node_agent WHERE credential_revoked_at IS NOT NULL").Scan(&revoked))
	require.Equal(t, deleted, revoked)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_node_config_version").Scan(&versions))
	require.Positive(t, versions)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_node_lifecycle_operation WHERE status='DONE'").Scan(&operations))
	require.GreaterOrEqual(t, operations, 4)
	t.Logf("retained original lifecycle history: deleted=%d revoked=%d config_versions=%d completed_operations=%d", deleted, revoked, versions, operations)
}
