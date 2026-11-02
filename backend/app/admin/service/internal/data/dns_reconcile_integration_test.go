//go:build integration && m404_review

package data

import (
	"database/sql"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	atlas "ariga.io/atlas/sql/migrate"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsreconcileaction"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

func m404PG(t *testing.T, suffix string, create bool) (*sql.DB, *ent.Client) {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M404_DEPENDENCIES"))
	require.NoError(t, e, "explicit fresh M404 loopback fixture required")
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "cdn_go_m404_tests", config.Database)
	require.Equal(t, "/cdn_go_m404_tests", u.Path)
	require.Contains(t, []string{"repair", "safety", "orphan", "concurrent", "upgrade", "recovery", "receipt", "superseded"}, suffix)
	name := "cdn_go_m404_" + suffix
	if create {
		db, e := sql.Open("pgx", config.DSN)
		require.NoError(t, e)
		_, e = db.ExecContext(t.Context(), "CREATE DATABASE "+name)
		require.NoError(t, e, "only fresh owned databases; never reset retained successes")
		require.NoError(t, db.Close())
	}
	u.Path = "/" + name
	db, e := sql.Open("pgx", u.String())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}
func m404Migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Check(t.Context(), db))
}

// R-DNS-02～07/U-062: actual PostgreSQL transactions/constraints, not SQLite-only evidence.
func TestM404PostgresDomains(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *ent.Client, string)
	}{{"repair", runM404Repair}, {"safety", runM404Safety}, {"orphan", runM404Orphan}} {
		t.Run(tc.name, func(t *testing.T) { db, c := m404PG(t, tc.name, true); m404Migrate(t, db); tc.run(t, c, "postgres") })
	}
}
func TestM404PostgresConcurrentApproval(t *testing.T) {
	db, c := m404PG(t, "concurrent", true)
	m404Migrate(t, db)
	f := newM402(t, c, "postgres")
	_, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	rows := m404Scan(t, f)
	q := &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: rows[0].RowKey, Action: "ADD", ObjectDigest: rows[0].ObjectDigest, Confirmed: true}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, e := f.repo.ApplyReconcile(f.ctx, q, 1); results <- e })
	}
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, c.DNSReconcileAction.Query().CountX(f.ctx))
	require.Zero(t, f.provider.creates)
}

// R-DNS-04/07/U-021: terminal uncertain deletes recover by a structurally read-only successor.
func TestM404PostgresOrphanRecovery(t *testing.T) {
	db, c := m404PG(t, "recovery", true)
	m404Migrate(t, db)
	for _, terminal := range []outbox.Status{outbox.StatusFAILED, outbox.StatusCANCELLED} {
		f := newM402(t, c, "postgres")
		r := dnsprovider.Record{ID: "FAKE_PG_ORPHAN", ZoneID: "zone-1", Name: "pg-orphan.example.co.uk", Type: "A", Values: []string{"192.0.2.80"}, TTL: 600, Line: "DEFAULT", Enabled: true}
		f.provider.rows[r.ID] = r
		rows := m404Scan(t, f)
		task := m404Apply(t, f, rows[0])
		f.provider.loseDelete = true
		require.Error(t, m404Run(t, f, task.Id))
		o := c.Outbox.GetX(f.ctx, task.Id)
		if terminal == outbox.StatusCANCELLED {
			_, e := f.repo.System.CancelTask(f.ctx, &pb.CancelSystemTaskRequest{Id: o.ID, Revision: o.Revision})
			require.NoError(t, e)
		} else {
			c.Outbox.UpdateOne(o).SetStatus(terminal).SaveX(f.ctx)
		}
		o = c.Outbox.GetX(f.ctx, task.Id)
		next, e := f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: o.ID, Revision: o.Revision})
		require.NoError(t, e)
		a := c.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(next.Id)).OnlyX(f.ctx)
		require.Equal(t, "VERIFY_DELETE", a.Action)
		require.NoError(t, m404Run(t, f, next.Id))
		require.Equal(t, 1, f.provider.deletes)
		require.Equal(t, terminal, c.Outbox.GetX(f.ctx, task.Id).Status)
		for _, a := range c.DNSReconcileAction.Query().Where(dnsreconcileaction.RootDomainIDEQ(f.root.Id)).AllX(f.ctx) {
			require.True(t, a.ReadbackConfirmed)
		}
		require.NoError(t, f.repo.DeleteRoot(f.ctx, f.root.Id))
		require.NoError(t, f.repo.DeleteAccount(f.ctx, f.account.Id))
	}
}
func m404MigrationFS(t *testing.T, through string, bad bool) fstest.MapFS {
	t.Helper()
	source := fstest.MapFS{}
	var files []atlas.File
	require.NoError(t, fs.WalkDir(migrations.Files, ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || !strings.HasSuffix(name, ".sql") || name > through {
			return nil
		}
		raw, e := migrations.Files.ReadFile(name)
		if e != nil {
			return e
		}
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
		return nil
	}))
	if bad {
		name := "0021_test_only_failure.sql"
		raw := []byte("CREATE TABLE cdn_m404_rollback_probe(id bigint); SELECT * FROM cdn_m404_absent;")
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	h, e := atlas.NewHashFile(files)
	require.NoError(t, e)
	raw, e := h.MarshalText()
	require.NoError(t, e)
	source["atlas.sum"] = &fstest.MapFile{Data: raw}
	return source
}
func TestM404PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := m404PG(t, "upgrade", true)
	prior, e := migrate.New(m404MigrationFS(t, "0019_zz", false), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, prior.Apply(t.Context(), db))
	_, e = db.ExecContext(t.Context(), "INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(9007199254740993,'FAKE M404 preserved',true,80,0,1,now(),now())")
	require.NoError(t, e)
	broken, e := migrate.New(m404MigrationFS(t, "0020_zz", true), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.Error(t, broken.Apply(t.Context(), db))
	var present bool
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('cdn_dns_reconcile_action') IS NOT NULL").Scan(&present))
	require.False(t, present)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('cdn_m404_rollback_probe') IS NOT NULL").Scan(&present))
	require.False(t, present)
	m404Migrate(t, db)
	var name string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT name FROM cdn_area WHERE id=9007199254740993").Scan(&name))
	require.Equal(t, "FAKE M404 preserved", name)
}

// Read-only reuse after final success never migrates, seeds or replays provider effects.
func TestM404RetainedPostgresReuse(t *testing.T) {
	for _, name := range []string{"repair", "safety", "orphan", "concurrent", "upgrade", "recovery", "receipt", "superseded"} {
		t.Run(name, func(t *testing.T) {
			db, c := m404PG(t, name, false)
			r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
			require.NoError(t, e)
			require.NoError(t, r.Check(t.Context(), db))
			var count int
			require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_schema_migrations").Scan(&count))
			require.Equal(t, 20, count)
			ctx := appViewer.NewSystemViewerContext(t.Context())
			var unique bool
			require.NoError(t, db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid WHERE c.relname='cdn_dns_reconcile_action_outbox_id_key' AND i.indisunique)").Scan(&unique))
			require.True(t, unique)
			states, e := c.DNSRecordState.Query().All(ctx)
			require.NoError(t, e)
			switch name {
			case "repair", "superseded":
				require.Len(t, states, 1)
				s := states[0]
				require.Equal(t, s.DesiredGeneration, s.ReadbackGeneration)
				require.Zero(t, s.IntentGeneration)
				require.NotEmpty(t, s.ProviderRecordID)
				var actual dnsprovider.Record
				require.NoError(t, json.Unmarshal(s.AppliedJSON, &actual))
				expected := "192.0.2.10"
				if name == "superseded" {
					expected = "192.0.2.20"
				}
				require.Equal(t, []string{expected}, actual.Values)
			case "safety":
				require.Len(t, states, 1)
				require.Equal(t, states[0].DesiredGeneration, states[0].IntentGeneration)
				require.Empty(t, states[0].ProviderRecordID)
				require.Zero(t, states[0].ReadbackGeneration)
			case "concurrent":
				require.Len(t, states, 1)
				require.Zero(t, states[0].IntentGeneration)
				require.Zero(t, states[0].ReadbackGeneration)
				require.Equal(t, 1, c.DNSReconcileAction.Query().CountX(ctx))
			case "orphan", "recovery":
				require.Empty(t, states)
				require.Zero(t, c.RootDomain.Query().CountX(ctx))
				require.Zero(t, c.DNSAccount.Query().CountX(ctx))
				actions, e := c.DNSReconcileAction.Query().All(ctx)
				require.NoError(t, e)
				expected := 1
				if name == "recovery" {
					expected = 4
				}
				require.Len(t, actions, expected)
				for _, a := range actions {
					require.True(t, a.ReadbackConfirmed)
				}
			case "receipt":
				require.Len(t, states, 1)
				s := states[0]
				require.Zero(t, s.IntentGeneration)
				require.Empty(t, s.IntentJSON)
				require.Empty(t, s.ProviderRecordID)
				task := c.Outbox.GetX(ctx, s.TaskID)
				require.Equal(t, outbox.StatusRETRY, task.Status)
				require.Equal(t, "LICENSE_READ_ONLY", task.LastError)
			case "upgrade":
				require.Empty(t, states)
				var name string
				require.NoError(t, db.QueryRowContext(ctx, "SELECT name FROM cdn_area WHERE id=9007199254740993").Scan(&name))
				require.Equal(t, "FAKE M404 preserved", name)
			}
		})
	}
}
