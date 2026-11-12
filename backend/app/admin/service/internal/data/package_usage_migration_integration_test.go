//go:build integration

package data

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageusagequota"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

// U-077: existing counters remain pending on upgrade, quota capture does not
// assert a historical value, and failure late in the migration rolls back DDL.
func TestM507PostgresUsageMigrationAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	const version = "0029_package_usage.sql"
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	priorFiles := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= version {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		priorFiles[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	checksum, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := checksum.MarshalText()
	require.NoError(t, err)
	priorFiles["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(priorFiles, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))

	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	f := newM403(t, c, "postgres")
	group := c.PackageGroup.Create().SetName("FAKE M507 prior group").SaveX(f.dns.ctx)
	plan := c.PackagePlan.Create().SetName("FAKE M507 prior plan").SetGroupID(group.ID).SetAreaID(f.nodes[0].AreaID).
		SetSaleScope("PUBLIC").SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SaveX(f.dns.ctx)
	now := f.dns.now.UTC().Truncate(time.Minute)
	p := c.UserPackage.Create().SetUserID(2101).SetPlanID(plan.ID).SetName("FAKE M507 prior sale").
		SetPlanSnapshotJSON(json.RawMessage(`{"trafficQuotaBytes":"100"}`)).
		SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SetRootDomain(f.dns.root.GetDomain()).
		SetDNSAccountID(f.dns.root.GetDnsAccountId()).SetCnameLabel("abcdef123457").
		SetCnameFqdn("abcdef123457." + f.dns.root.GetDomain()).SetLineFqdn(f.group.GetResolveLabel() + "." + f.dns.root.GetDomain()).
		SetStartedAt(now).SetExpiresAt(now.Add(time.Hour)).SetCnameDeleteAfter(now.Add(25 * time.Hour)).
		SetCurrentMonthStart(biz.PackageMonthStart(now, time.UTC)).SaveX(f.dns.ctx)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_usage_minute
		(node_id,resource_type,resource_id,minute,body_bytes_out,bytes_out)
		VALUES ($1,'site',9007,$2,123,145)`, f.nodes[0].ID, now)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE TABLE cdn_usage_package_minute (probe bigint)")
	require.NoError(t, err)

	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), version)
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var missing bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_package_usage_quota') IS NULL").Scan(&missing))
	require.True(t, missing)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*)=0 FROM information_schema.columns
		WHERE table_name='cdn_usage_minute' AND column_name='user_package_id'`).Scan(&missing))
	require.True(t, missing)
	_, err = db.ExecContext(ctx, "DROP TABLE cdn_usage_package_minute")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))

	var body int64
	var pending bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT body_bytes_out, user_id IS NULL AND user_package_id IS NULL
		FROM cdn_usage_minute WHERE node_id=$1 AND resource_type='site' AND resource_id=9007 AND minute=$2`, f.nodes[0].ID, now).Scan(&body, &pending))
	require.EqualValues(t, 123, body)
	require.True(t, pending)
	_, err = db.ExecContext(ctx, "UPDATE cdn_usage_minute SET user_id=2101 WHERE resource_id=9007")
	require.Error(t, err, "ownership must be a paired attribution")
	quota := c.PackageUsageQuota.Query().Where(packageusagequota.UserPackageIDEQ(p.ID)).OnlyX(f.dns.ctx)
	require.EqualValues(t, 100, quota.BaseBytes)
	require.WithinDuration(t, time.Now(), quota.EffectiveAt, time.Minute)
	require.Zero(t, c.UsagePackageMinute.Query().CountX(f.dns.ctx))
}
