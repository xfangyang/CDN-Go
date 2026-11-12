//go:build integration

package data

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

// U-086: a prior database gets a nullable cutoff without inventing deletion
// timestamps, and the normal migrator rolls the new column back on failure.
func TestM510PostgresDeletedPackageMigration_U086(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	const version = "0032_user_package_deleted_at.sql"
	const failure = "0033_m510_failure.sql"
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

	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	f := newM403(t, c, "postgres")
	group := c.PackageGroup.Create().SetName("FAKE M510 prior group").SaveX(f.dns.ctx)
	plan := c.PackagePlan.Create().SetName("FAKE M510 prior plan").SetGroupID(group.ID).SetAreaID(f.nodes[0].AreaID).
		SetSaleScope("PUBLIC").SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SaveX(f.dns.ctx)
	now := f.dns.now.UTC().Truncate(time.Minute)
	create := func(label string, status userpackage.Status) *ent.UserPackage {
		return c.UserPackage.Create().SetUserID(2101).SetPlanID(plan.ID).SetName("FAKE M510 prior sale").
			SetPlanSnapshotJSON(json.RawMessage(`{"trafficQuotaBytes":"100"}`)).SetStatus(status).
			SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SetRootDomain(f.dns.root.GetDomain()).
			SetDNSAccountID(f.dns.root.GetDnsAccountId()).SetCnameLabel(label).
			SetCnameFqdn(label + "." + f.dns.root.GetDomain()).SetLineFqdn(f.group.GetResolveLabel() + "." + f.dns.root.GetDomain()).
			SetStartedAt(now).SetExpiresAt(now.Add(time.Hour)).SetCnameDeleteAfter(now.Add(25 * time.Hour)).
			SetCurrentMonthStart(now).SetUsedBytes(123).SaveX(f.dns.ctx)
	}
	active := create("abcdef510001", userpackage.StatusACTIVE)
	deleted := create("abcdef510002", userpackage.StatusDELETED)

	raw, err := migrations.Files.ReadFile(version)
	require.NoError(t, err)
	add(version, raw)
	add(failure, []byte("SELECT 1 / 0;\n"))
	require.ErrorContains(t, runner().Apply(ctx, db), failure)
	var missing bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*)=0 FROM information_schema.columns
		WHERE table_name='cdn_user_package' AND column_name='deleted_at'`).Scan(&missing))
	require.True(t, missing)

	current, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	for _, prior := range []*ent.UserPackage{active, deleted} {
		row := c.UserPackage.GetX(f.dns.ctx, prior.ID)
		require.Equal(t, prior.Status, row.Status)
		require.Equal(t, prior.CnameFqdn, row.CnameFqdn)
		require.Equal(t, prior.UsedBytes, row.UsedBytes)
		require.Nil(t, row.DeletedAt)
	}
	_, err = db.ExecContext(ctx, "UPDATE cdn_user_package SET deleted_at=$2 WHERE id=$1", active.ID, now)
	require.ErrorContains(t, err, "cdn_user_package_deleted_at_status")
}
