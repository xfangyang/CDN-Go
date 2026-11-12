//go:build integration

package data

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

// The historical schema has no website_limit column. Keep these upgrade
// fixtures independent of the currently generated insert statement.
func insertLegacyPackagePlan(t *testing.T, ctx context.Context, db *sql.DB, name string, domainLimit uint32, group, area, line, root uint64) uint64 {
	t.Helper()
	var id uint64
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO cdn_package_plan
		(created_at,updated_at,name,sale_scope,domain_limit,group_id,area_id,line_group_id,root_domain_id)
		VALUES (now(),now(),$1,'PUBLIC',$2,$3,$4,$5,$6) RETURNING id`,
		name, domainLimit, group, area, line, root).Scan(&id))
	return id
}

// U-085 / R-PKG-19: the existing catalog receives an unlimited website
// quota without changing other limits, and a failed upgrade remains atomic.
func TestM511PostgresPackageChangeMigration(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	const version = "0033_package_change.sql"
	const failure = "0034_m511_failure.sql"
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	files := fstest.MapFS{}
	var manifest []atlas.File
	add := func(name string, raw []byte) {
		files[name] = &fstest.MapFile{Data: raw}
		manifest = append(manifest, atlas.NewLocalFile(name, raw))
	}
	runner := func() *migrate.Runner {
		checksum, err := atlas.NewHashFile(manifest)
		require.NoError(t, err)
		raw, err := checksum.MarshalText()
		require.NoError(t, err)
		files["atlas.sum"] = &fstest.MapFile{Data: raw}
		result, err := migrate.New(files, migrate.Options{Service: migrate.Master})
		require.NoError(t, err)
		return result
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".sql") && name < version {
			raw, err := migrations.Files.ReadFile(name)
			require.NoError(t, err)
			add(name, raw)
		}
	}
	require.NoError(t, runner().Apply(ctx, db))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	fixture := newM403(t, client, "postgres")
	group := client.PackageGroup.Create().SetName("FAKE M511 previous catalog").SaveX(fixture.dns.ctx)
	planID := insertLegacyPackagePlan(t, ctx, db, "FAKE M511 previous plan", 17,
		group.ID, fixture.nodes[0].AreaID, fixture.group.Id, fixture.dns.root.Id)

	raw, err := migrations.Files.ReadFile(version)
	require.NoError(t, err)
	add(version, raw)
	add(failure, []byte("SELECT 1 / 0;\n"))
	require.ErrorContains(t, runner().Apply(ctx, db), failure)
	var rolledBack bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT to_regclass('cdn_package_change') IS NULL
		AND NOT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_name='cdn_package_plan' AND column_name='website_limit')`).Scan(&rolledBack))
	require.True(t, rolledBack)

	current, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	plan := client.PackagePlan.GetX(fixture.dns.ctx, planID)
	require.Zero(t, plan.WebsiteLimit)
	require.EqualValues(t, 17, plan.DomainLimit)
	require.Zero(t, client.PackageChange.Query().CountX(fixture.dns.ctx))
	_, err = db.ExecContext(ctx, "UPDATE cdn_package_plan SET website_limit=-1 WHERE id=$1", planID)
	require.ErrorContains(t, err, "cdn_package_plan_website_limit")
}
