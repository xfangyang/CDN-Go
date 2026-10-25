//go:build integration && m402_review

package data

import (
	"context"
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
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

func m402PG(t *testing.T, suffix string, create bool) (*sql.DB, *ent.Client) {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M402_DEPENDENCIES"))
	require.NoError(t, e, "explicit retained local fixture required")
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "cdn_go_m402_tests", config.Database)
	require.Contains(t, []string{"accounts", "known", "ownership", "concurrent", "upgrade"}, suffix)
	name := "cdn_go_m402_" + suffix
	if create {
		u.Path = "/cdn_go_m402_tests"
		admin, e := sql.Open("pgx", u.String())
		require.NoError(t, e)
		_, e = admin.ExecContext(t.Context(), "CREATE DATABASE "+name)
		require.NoError(t, e, "candidate creation is one time; use retained reuse test afterward")
		require.NoError(t, admin.Close())
	}
	u.Path = "/" + name
	db, e := sql.Open("pgx", u.String())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}
func m402Migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Check(t.Context(), db))
}

// R-DNS-01/05/06/07/U-056/U-057: actual PG constraints, transactions and native-ID recovery.
func TestM402PostgresDomains(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *ent.Client, string)
	}{{"accounts", runM402Accounts}, {"known", runM402KnownRecovery}, {"ownership", runM402Ownership}} {
		t.Run(tc.name, func(t *testing.T) { db, c := m402PG(t, tc.name, true); m402Migrate(t, db); tc.run(t, c, "postgres") })
	}
}
func TestM402PostgresConcurrentConfirmation(t *testing.T) {
	db, c := m402PG(t, "concurrent", true)
	m402Migrate(t, db)
	f := newM402(t, c, "postgres")
	f.provider.loseCreate = true
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	p, e := f.repo.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: s.ID, ProviderRecordId: "native-1"})
	require.NoError(t, e)
	q := &pb.ConfirmDNSOwnershipRequest{Id: s.ID, ProviderRecordId: p.ProviderRecordId, ExpectedGeneration: p.ExpectedGeneration, IntentGeneration: p.IntentGeneration, ObjectDigest: p.ObjectDigest, Confirmed: true}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Go(func() { _, e := f.repo.ConfirmOwnership(f.ctx, q, 1); results <- e })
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
	require.Equal(t, 1, f.provider.creates)
	require.Zero(t, f.provider.updates)
	row := c.DNSRecordState.GetX(f.ctx, s.ID)
	var audit []dnsOwnershipReceipt
	require.NoError(t, json.Unmarshal(row.OwnershipConfirmations, &audit))
	require.Len(t, audit, 1)
	_, e = db.ExecContext(t.Context(), "UPDATE cdn_dns_record_state SET readback_generation=desired_generation+1 WHERE id=$1", s.ID)
	require.Error(t, e)
	_, e = db.ExecContext(t.Context(), "UPDATE cdn_root_domain SET dns_account_id=999999 WHERE id=$1", f.root.Id)
	require.Error(t, e)
	_, e = db.ExecContext(t.Context(), "UPDATE cdn_dns_account SET ttl=0 WHERE id=$1", f.account.Id)
	require.Error(t, e)
}

func m402MigrationFiles(t *testing.T, through string, bad bool) fstest.MapFS {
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
		name := "0018_test_only_fail.sql"
		raw := []byte("CREATE TABLE cdn_m402_rollback_probe(id bigint); SELECT * FROM cdn_m402_missing_table;")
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

// Additive migrations preserve prior data, repeat cleanly and roll back all pending DDL on error.
func TestM402PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := m402PG(t, "upgrade", true)
	prior, e := migrate.New(m402MigrationFiles(t, "0015_zz", false), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, prior.Apply(t.Context(), db))
	_, e = db.ExecContext(t.Context(), "INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(9007199254740993,'FAKE M402 old data',true,80,0,1,now(),now())")
	require.NoError(t, e)
	broken, e := migrate.New(m402MigrationFiles(t, "0017_zz", true), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.Error(t, broken.Apply(t.Context(), db))
	var found bool
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('cdn_dns_account') IS NOT NULL").Scan(&found))
	require.False(t, found)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('cdn_m402_rollback_probe') IS NOT NULL").Scan(&found))
	require.False(t, found)
	m402Migrate(t, db)
	var name string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT name FROM cdn_area WHERE id=9007199254740993").Scan(&name))
	require.Equal(t, "FAKE M402 old data", name)
}

// Reuse the successful final DBs without migration, seeding, mutation or effect replay.
func TestM402RetainedPostgresReuse(t *testing.T) {
	for _, name := range []string{"accounts", "known", "ownership", "concurrent", "upgrade"} {
		t.Run(name, func(t *testing.T) {
			db, _ := m402PG(t, name, false)
			r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
			require.NoError(t, e)
			require.NoError(t, r.Check(context.Background(), db))
			var count int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM cdn_schema_migrations").Scan(&count))
			require.Equal(t, 17, count)
		})
	}
}
