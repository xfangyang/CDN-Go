//go:build integration && m403_review

package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	atlas "ariga.io/atlas/sql/migrate"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

var m403PGCases = []string{"crud", "publication", "unexecuted", "binding", "ip", "lifecycle", "replacement", "concurrent", "atomic", "upgrade", "multiroot"}

func TestM403PostgresMultiRoot(t *testing.T) {
	db, c := m403PG(t, "multiroot", true)
	m403Migrate(t, db)
	runM403MultiRoot(t, c, "postgres")
	m403RecordPassed(t, db, "multiroot")
}

func m403PG(t *testing.T, suffix string, create bool) (*sql.DB, *ent.Client) {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M403_DEPENDENCIES"))
	require.NoError(t, e)
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "cdn_go_m403_tests", config.Database)
	require.True(t, slices.Contains(m403PGCases, suffix))
	if create {
		admin, e := sql.Open("pgx", config.DSN)
		require.NoError(t, e)
		_, e = admin.ExecContext(t.Context(), "CREATE DATABASE cdn_go_m403_"+suffix)
		require.NoError(t, e, "candidate creation is once; reuse passed data afterward")
		require.NoError(t, admin.Close())
	}
	u.Path = "/cdn_go_m403_" + suffix
	db, e := sql.Open("pgx", u.String())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}
func m403Migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Check(t.Context(), db))
}

type m403TableReceipt struct {
	Count  int    `json:"count"`
	SHA256 string `json:"sha256"`
}

func m403Snapshot(t *testing.T, db *sql.DB) map[string]m403TableReceipt {
	t.Helper()
	rows, e := db.QueryContext(t.Context(), "SELECT tablename FROM pg_tables WHERE schemaname=current_schema() ORDER BY tablename")
	require.NoError(t, e)
	var tables []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		tables = append(tables, s)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	result := map[string]m403TableReceipt{}
	for _, table := range tables {
		var raw string
		var count int
		query := "SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text,count(*) FROM \"" + strings.ReplaceAll(table, "\"", "\"\"") + "\" t"
		require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&raw, &count))
		hash := sha256.Sum256([]byte(raw))
		result[table] = m403TableReceipt{Count: count, SHA256: hex.EncodeToString(hash[:])}
	}
	return result
}
func m403RecordPassed(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	require.False(t, t.Failed())
	raw, e := json.MarshalIndent(m403Snapshot(t, db), "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(os.Getenv("CDN_M403_DEPENDENCIES")), "pg-"+name+".json"), append(raw, '\n'), 0o600))
}

// R-LINE-01..06/U-045/U-058..061 on actual PG constraints and durable transactions.
func TestM403PostgresDomains(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *ent.Client, string)
	}{{"crud", runM403CRUD}, {"publication", runM403Publication}, {"unexecuted", runM403Unexecuted}, {"binding", runM403Binding}, {"ip", runM403IP}, {"lifecycle", runM403Lifecycle}, {"replacement", runM403Replacement}} {
		t.Run(tc.name, func(t *testing.T) {
			db, c := m403PG(t, tc.name, true)
			m403Migrate(t, db)
			tc.run(t, c, "postgres")
			m403RecordPassed(t, db, tc.name)
		})
	}
}

func TestM403PostgresConcurrentRevision(t *testing.T) {
	db, c := m403PG(t, "concurrent", true)
	m403Migrate(t, db)
	f := newM403(t, c, "postgres")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, e := f.lines.SaveMembers(f.dns.ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: f.group.Revision, Members: []*pb.LineMemberInput{m403Input(f.nodes[0], "DEFAULT", false)}})
			results <- e
		})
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
	require.Equal(t, uint64(2), c.LineGroup.GetX(f.dns.ctx, f.group.Id).Revision)
	require.Equal(t, 1, c.LineMember.Query().CountX(f.dns.ctx))
	require.Zero(t, c.DNSRecordState.Query().CountX(f.dns.ctx))
	// The zero primary-IP sentinel participates in actual PG uniqueness.
	require.Error(t, c.LineMember.Create().SetLineGroupID(f.group.Id).SetNodeID(f.nodes[0].ID).SetIPSnapshot(f.nodes[0].MainIP).SetDNSLine("DEFAULT").Exec(f.dns.ctx))
	m403RecordPassed(t, db, "concurrent")
}

func TestM403PostgresAtomicMemberOutbox(t *testing.T) {
	db, c := m403PG(t, "atomic", true)
	m403Migrate(t, db)
	f := newM403(t, c, "postgres")
	f.source.roots = []uint64{f.dns.root.Id}
	reject := true
	c.Outbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if v, ok := m.Field("type"); reject && ok && v == biz.DNSRecordTaskType {
				return nil, errors.New("FAKE_M403 forced outbox failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	_, e := f.lines.SaveMembers(f.dns.ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: f.group.Revision, Members: []*pb.LineMemberInput{m403Input(f.nodes[0], "DEFAULT", false)}})
	require.Error(t, e)
	require.Zero(t, c.LineMember.Query().CountX(f.dns.ctx))
	require.Zero(t, c.DNSRecordState.Query().CountX(f.dns.ctx))
	require.Zero(t, c.DNSRecordTask.Query().CountX(f.dns.ctx))
	require.Equal(t, uint64(1), c.LineGroup.GetX(f.dns.ctx, f.group.Id).Revision)
	reject = false
	f.save(t, m403Input(f.nodes[0], "DEFAULT", false))
	f.drain(t)
	require.Len(t, f.dns.provider.rows, 1)
	m403RecordPassed(t, db, "atomic")
}

func m403MigrationFiles(t *testing.T, through string, bad bool) fstest.MapFS {
	t.Helper()
	source := fstest.MapFS{}
	files := []atlas.File{}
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
		name := "0020_m403_test_only_fail.sql"
		raw := []byte("CREATE TABLE cdn_m403_rollback_probe(id bigint); SELECT * FROM cdn_m403_missing_table;")
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	hashes, e := atlas.NewHashFile(files)
	require.NoError(t, e)
	raw, e := hashes.MarshalText()
	require.NoError(t, e)
	source["atlas.sum"] = &fstest.MapFile{Data: raw}
	return source
}
func TestM403PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := m403PG(t, "upgrade", true)
	prior, e := migrate.New(m403MigrationFiles(t, "0017_zz", false), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, prior.Apply(t.Context(), db))
	_, e = db.ExecContext(t.Context(), "INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(9007199254740993,'FAKE_M403 retained prior area',true,80,0,1,now(),now())")
	require.NoError(t, e)
	broken, e := migrate.New(m403MigrationFiles(t, "0019_zz", true), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.Error(t, broken.Apply(t.Context(), db))
	for _, table := range []string{"cdn_line_group", "cdn_line_member", "cdn_m403_rollback_probe"} {
		var found bool
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass($1) IS NOT NULL", table).Scan(&found))
		require.False(t, found)
	}
	m403Migrate(t, db)
	var name string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT name FROM cdn_area WHERE id=9007199254740993").Scan(&name))
	require.Equal(t, "FAKE_M403 retained prior area", name)
	m403RecordPassed(t, db, "upgrade")
}

// No migration, seeding, fixture recreation or DNS effect on exact final retained datasets.
func TestM403RetainedPostgresReuse(t *testing.T) {
	for _, name := range m403PGCases {
		t.Run(name, func(t *testing.T) {
			db, _ := m403PG(t, name, false)
			raw, e := os.ReadFile(filepath.Join(filepath.Dir(os.Getenv("CDN_M403_DEPENDENCIES")), "pg-"+name+".json"))
			require.NoError(t, e)
			var expected map[string]m403TableReceipt
			require.NoError(t, json.Unmarshal(raw, &expected))
			require.Equal(t, expected, m403Snapshot(t, db))
		})
	}
}
