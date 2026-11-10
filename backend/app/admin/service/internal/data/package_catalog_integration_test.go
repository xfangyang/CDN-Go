//go:build integration

package data

import (
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/dnsprovider"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func m501Postgres(t *testing.T) *ent.Client {
	t.Helper()
	db, _ := migrationStartupPostgres(t)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Check(t.Context(), db))
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}

func m501Repo(f *m403Fixture) *PackageRepo {
	f.lines.References = NewPackageLineReferences(f.dns.repo)
	return NewPackageRepo(f.lines)
}

func m501Group(t *testing.T, repo *PackageRepo, f *m403Fixture, name string) *pb.PackageGroup {
	t.Helper()
	group, err := repo.CreateGroup(f.dns.ctx, &pb.CreatePackageGroupRequest{Data: &pb.PackageGroup{Name: &name}})
	require.NoError(t, err)
	return group
}

func m501Plan(f *m403Fixture, group uint64) *pb.CreatePackagePlanRequest {
	return &pb.CreatePackagePlanRequest{Data: &pb.PackagePlan{
		Name: trans.Ptr("FAKE M501 plan"), GroupId: &group, AreaId: &f.nodes[0].AreaID,
		LineGroupId: &f.group.Id, RootDomainId: &f.dns.root.Id,
		SaleScope: trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_ASSIGNED),
		Enabled:   trans.Ptr(true), PriceMonth: trans.Ptr("99999999999999.000001"),
		PriceYear: trans.Ptr("0"), TrafficQuotaBytes: trans.Ptr(int64(9007199254740993)),
	}}
}

func m501NoDNS(t *testing.T, f *m403Fixture, c *ent.Client) {
	t.Helper()
	require.Zero(t, c.DNSRecordState.Query().CountX(f.dns.ctx))
	require.Zero(t, c.DNSRecordTask.Query().CountX(f.dns.ctx))
	require.Empty(t, f.dns.provider.rows)
	require.Zero(t, f.dns.provider.creates)
	require.Zero(t, f.dns.provider.deletes)
}

// R-PKG-01, R-PKG-04, R-LINE-06, R-DNS-01, U-066/U-067: actual transaction and catalog semantics.
func TestM501PostgresCatalog(t *testing.T) {
	c := m501Postgres(t)
	f := newM403(t, c, "postgres")
	r := m501Repo(f)
	ctx := f.dns.ctx
	g := m501Group(t, r, f, "FAKE M501 group")
	req := m501Plan(f, g.Id)
	for _, price := range []string{"-1", "0.0000001", "100000000000000"} {
		req.Data.PriceMonth = &price
		_, err := r.CreatePlan(ctx, req)
		require.True(t, pb.IsPackageCatalogErrorReasonInvalidPrice(err), err)
	}
	req = m501Plan(f, g.Id)

	// Every chosen line is checked at its exact root, including when no members are online.
	// Cloudflare's default-only target rejects an unsupported saved member.
	f.save(t, m403Input(f.nodes[0], "CN_TELECOM", false))
	_, err := r.CreatePlan(ctx, req)
	require.Error(t, err)
	require.Zero(t, c.PackagePlan.Query().CountX(ctx))
	f.save(t, m403Input(f.nodes[0], "DEFAULT", false))
	require.NoError(t, c.RootDomain.UpdateOneID(f.dns.root.Id).SetEnabled(false).Exec(ctx))
	_, err = r.CreatePlan(ctx, req)
	require.True(t, pb.IsPackageCatalogErrorReasonInvalidRoot(err), err)
	require.NoError(t, c.RootDomain.UpdateOneID(f.dns.root.Id).SetEnabled(true).Exec(ctx))
	require.NoError(t, c.DNSAccount.UpdateOneID(f.dns.account.Id).SetEnabled(false).Exec(ctx))
	_, err = r.CreatePlan(ctx, req)
	require.True(t, pb.IsPackageCatalogErrorReasonInvalidRoot(err), err)
	require.NoError(t, c.DNSAccount.UpdateOneID(f.dns.account.Id).SetEnabled(true).Exec(ctx))
	require.NoError(t, c.Area.UpdateOneID(f.nodes[0].AreaID).SetEnabled(false).Exec(ctx))
	_, err = r.CreatePlan(ctx, req)
	require.True(t, pb.IsPackageCatalogErrorReasonInvalidLine(err), err)
	require.NoError(t, c.Area.UpdateOneID(f.nodes[0].AreaID).SetEnabled(true).Exec(ctx))

	backupArea, err := c.Area.Create().SetName("FAKE M501 backup").Save(ctx)
	require.NoError(t, err)
	backup, err := f.lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{
		Name: trans.Ptr("FAKE M501 backup"), AreaId: &backupArea.ID,
	}})
	require.NoError(t, err)
	req.Data.BackupLineGroupId = &backup.Id
	require.NoError(t, c.Area.UpdateOneID(backupArea.ID).SetEnabled(false).Exec(ctx))
	_, err = r.CreatePlan(ctx, req)
	require.True(t, pb.IsPackageCatalogErrorReasonInvalidLine(err), err)
	require.NoError(t, c.Area.UpdateOneID(backupArea.ID).SetEnabled(true).Exec(ctx))

	p, err := r.CreatePlan(ctx, req)
	require.NoError(t, err)
	p, err = r.GetPlan(ctx, p.Id)
	require.NoError(t, err)
	require.Equal(t, "99999999999999.000001", p.GetPriceMonth())
	require.Equal(t, "0", p.GetPriceYear())
	require.Nil(t, p.PriceQuarter)
	require.Equal(t, int64(9007199254740993), p.GetTrafficQuotaBytes())
	require.Equal(t, backup.Id, p.GetBackupLineGroupId())
	q := &paging.PagingRequest{}
	list, err := r.ListPlans(ctx, q)
	require.NoError(t, err)
	require.Equal(t, uint64(1), list.Total)
	require.Equal(t, p.GetPriceMonth(), list.Items[0].GetPriceMonth())
	projectedPlans, err := r.ListPlans(ctx, &paging.PagingRequest{
		FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "priceMonth"}},
	})
	require.NoError(t, err)
	require.Equal(t, list.Total, projectedPlans.Total)
	require.Equal(t, p.GetPriceMonth(), projectedPlans.Items[0].GetPriceMonth())
	require.Nil(t, projectedPlans.Items[0].RootDomainId)

	// Required refs survive disable and protected plan-only member changes create no DNS.
	got := f.save(t, m403Input(f.nodes[1], "DEFAULT", false))
	require.Equal(t, uint64(1), got.Group.RootDomainCount)
	_, err = f.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: f.group.Id, Revision: got.Group.Revision, Members: []*pb.LineMemberInput{
		m403Input(f.nodes[1], "CN_TELECOM", false),
	}})
	require.Error(t, err)
	require.Equal(t, got.Group.Revision, c.LineGroup.GetX(ctx, f.group.Id).Revision)
	require.Error(t, f.lines.Delete(ctx, backup.Id, backup.Revision))
	require.Error(t, f.dns.repo.DeleteRoot(ctx, f.dns.root.Id))
	_, err = f.dns.repo.UpdateRoot(ctx, &pb.UpdateRootDomainRequest{
		Id: f.dns.root.Id, Revision: f.dns.root.Revision,
		Data:       &pb.RootDomain{Domain: trans.Ptr("replace.example.test")},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"domain"}},
	})
	require.Error(t, err)
	require.Error(t, f.dns.repo.DeleteAccount(ctx, f.dns.account.Id))
	m501NoDNS(t, f, c)

	// A different customer and a guessed ID use the same filtered detail query.
	customerGroup, err := c.UserGroup.Create().SetName("FAKE M501 customers").Save(ctx)
	require.NoError(t, err)
	for _, uid := range []uint64{2101, 2102} {
		require.NoError(t, c.CustomerProfile.Create().SetUserID(uid).SetUserGroupID(customerGroup.ID).Exec(ctx))
	}
	_, err = r.GetOffer(ctx, 2101, p.Id)
	require.Equal(t, 404, int(kerrors.Code(err)))
	p, err = r.SetAssignment(ctx, &pb.ChangePackagePlanAssignmentRequest{Id: p.Id, Revision: p.Revision, UserId: 2101}, true)
	require.NoError(t, err)
	offers, err := r.ListOffers(ctx, 2101, q)
	require.NoError(t, err)
	require.Equal(t, uint64(1), offers.Total)
	require.Len(t, offers.Items, 1)
	require.Equal(t, g.Id, offers.Items[0].GroupId)
	require.Equal(t, p.Id, offers.Items[0].Id)
	projectedOffers, err := r.ListOffers(ctx, 2101, &paging.PagingRequest{
		FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"groupName", "priceMonth"}},
	})
	require.NoError(t, err)
	require.Equal(t, uint64(1), projectedOffers.Total)
	require.Equal(t, g.GetName(), projectedOffers.Items[0].GroupName)
	require.Equal(t, p.GetPriceMonth(), projectedOffers.Items[0].GetPriceMonth())
	require.Zero(t, projectedOffers.Items[0].GroupId)
	_, err = r.ListOffers(ctx, 2101, &paging.PagingRequest{
		FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"rootDomainId"}},
	})
	require.Error(t, err)
	offers, err = r.ListOffers(ctx, 2102, q)
	require.NoError(t, err)
	require.Empty(t, offers.Items)
	require.Zero(t, offers.Total)
	_, err = r.GetOffer(ctx, 2102, p.Id)
	require.Equal(t, 404, int(kerrors.Code(err)))
	_, err = r.ListOffers(ctx, 2102, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"userId":2101}`}})
	require.Error(t, err)
	_, err = r.ListOffers(ctx, 2101, &paging.PagingRequest{NoPaging: trans.Ptr(true)})
	require.Error(t, err)

	p, err = r.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{Id: p.Id, Revision: p.Revision,
		Data: &pb.PackagePlan{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"price_month"}},
	})
	require.NoError(t, err)
	require.Nil(t, p.PriceMonth)
	require.Equal(t, "0", p.GetPriceYear())
	_, err = r.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{Id: p.Id, Revision: p.Revision - 1,
		Data: &pb.PackagePlan{Name: trans.Ptr("FAKE stale")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}},
	})
	require.True(t, pb.IsPackageCatalogErrorReasonConflictRevision(err), err)
	p, err = r.SetPlanEnabled(ctx, &pb.ChangePackagePlanStatusRequest{Id: p.Id, Revision: p.Revision}, false)
	require.NoError(t, err)
	require.Equal(t, 1, c.PackagePlanAssignment.Query().CountX(ctx))
	_, err = r.GetOffer(ctx, 2101, p.Id)
	require.Equal(t, 404, int(kerrors.Code(err)))
	err = r.DeleteGroup(ctx, &pb.DeletePackageGroupRequest{Id: g.Id, Revision: g.Revision, Confirmed: true})
	require.True(t, pb.IsPackageCatalogErrorReasonGroupInUse(err), err)
	require.Error(t, f.lines.Delete(ctx, backup.Id, backup.Revision))
	p, err = r.SetPlanEnabled(ctx, &pb.ChangePackagePlanStatusRequest{Id: p.Id, Revision: p.Revision}, true)
	require.NoError(t, err)
	_, err = r.GetOffer(ctx, 2101, p.Id)
	require.NoError(t, err)
	_, err = r.SetAssignment(ctx, &pb.ChangePackagePlanAssignmentRequest{Id: p.Id, Revision: p.Revision, UserId: 2101}, false)
	require.NoError(t, err)
	require.Zero(t, c.PackagePlanAssignment.Query().CountX(ctx))
	_, err = r.GetOffer(ctx, 2101, p.Id)
	require.Equal(t, 404, int(kerrors.Code(err)))
	public := m501Plan(f, g.Id)
	public.Data.Name = trans.Ptr("FAKE M501 public")
	public.Data.SaleScope = trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC)
	openPlan, err := r.CreatePlan(ctx, public)
	require.NoError(t, err)
	_, err = r.GetOffer(ctx, 2102, openPlan.Id)
	require.NoError(t, err)
	_, err = r.UpdateGroup(ctx, &pb.UpdatePackageGroupRequest{
		Id: g.Id, Revision: g.Revision, Data: &pb.PackageGroup{Visible: trans.Ptr(false)},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"visible"}},
	})
	require.NoError(t, err)
	_, err = r.GetOffer(ctx, 2102, openPlan.Id)
	require.Equal(t, 404, int(kerrors.Code(err)))
	m501NoDNS(t, f, c)
}

// U-067: whichever transaction wins, a deleted group never acquires a plan.
func TestM501PostgresGroupDeleteRace(t *testing.T) {
	c := m501Postgres(t)
	f := newM403(t, c, "postgres")
	r := m501Repo(f)
	group := m501Group(t, r, f, "FAKE M501 race")
	err := r.DeleteGroup(f.dns.ctx, &pb.DeletePackageGroupRequest{Id: group.Id, Revision: group.Revision})
	require.True(t, pb.IsPackageCatalogErrorReasonConfirmationRequired(err), err)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var createErr, deleteErr error
	wg.Go(func() {
		<-start
		_, createErr = r.CreatePlan(f.dns.ctx, m501Plan(f, group.Id))
	})
	wg.Go(func() {
		<-start
		deleteErr = r.DeleteGroup(f.dns.ctx, &pb.DeletePackageGroupRequest{Id: group.Id, Revision: group.Revision, Confirmed: true})
	})
	close(start)
	wg.Wait()
	require.NotEqual(t, createErr == nil, deleteErr == nil)
	if createErr == nil {
		require.True(t, pb.IsPackageCatalogErrorReasonGroupInUse(deleteErr), deleteErr)
		require.Equal(t, 1, c.PackageGroup.Query().CountX(f.dns.ctx))
		require.Equal(t, 1, c.PackagePlan.Query().CountX(f.dns.ctx))
	} else {
		require.True(t, pb.IsPackageCatalogErrorReasonInvalidGroup(createErr), createErr)
		require.Zero(t, c.PackageGroup.Query().CountX(f.dns.ctx))
		require.Zero(t, c.PackagePlan.Query().CountX(f.dns.ctx))
	}
	m501NoDNS(t, f, c)
}

// M5-01 installs over the actual 0022 history and rolls back all 0023 DDL on failure.
func TestM501PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	priorFiles := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= "0023_" {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		priorFiles[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	hashes, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := hashes.MarshalText()
	require.NoError(t, err)
	priorFiles["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(priorFiles, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	f := newM403(t, c, "postgres")
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)

	// An obstruction at the final table leaves none of the earlier catalog DDL committed.
	_, err = db.ExecContext(ctx, "CREATE TABLE cdn_package_plan_assignment (probe bigint)")
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), "0023_package_catalog.sql")
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var partial bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_package_group') IS NOT NULL OR to_regclass('cdn_package_plan') IS NOT NULL").Scan(&partial))
	require.False(t, partial)
	_, err = db.ExecContext(ctx, "DROP TABLE cdn_package_plan_assignment")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	require.Equal(t, f.group.GetName(), c.LineGroup.GetX(f.dns.ctx, f.group.Id).Name)
	require.Equal(t, f.dns.root.GetDomain(), c.RootDomain.GetX(f.dns.ctx, f.dns.root.Id).Domain)

	r := m501Repo(f)
	group := m501Group(t, r, f, "FAKE M501 after upgrade")
	_, err = r.CreatePlan(f.dns.ctx, m501Plan(f, group.Id))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "DELETE FROM cdn_package_group WHERE id=$1", group.Id)
	require.ErrorContains(t, err, "23503")
	m501NoDNS(t, f, c)
}

// U-066: monitoring can calculate a pause, but a validation root does not represent a DNS effect.
func TestM501PostgresMonitorPlanOnly(t *testing.T) {
	c := m501Postgres(t)
	f := newM405(t, c, "postgres")
	r := m501Repo(f.line)
	group := m501Group(t, r, f.line, "FAKE M501 monitor group")
	_, err := r.CreatePlan(f.ctx(), m501Plan(f.line, group.Id))
	require.NoError(t, err)
	f.line.save(t, m403Input(f.line.nodes[0], "DEFAULT", false))
	f.line.dns.repo.BuildProvider = func(dnsprovider.Config) (dnsprovider.Provider, error) {
		return nil, &dnsprovider.Error{Kind: dnsprovider.Transport}
	}

	f.round(t, false)
	f.next(t)
	f.round(t, false)
	settings, err := f.repo.GetSettings(f.ctx())
	require.NoError(t, err)
	_, err = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{
		Revision: settings.Revision, Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(true)},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}},
	})
	require.NoError(t, err)
	f.next(t)
	f.round(t, false)
	f.line.dns.now = f.now().Add(5 * time.Second)
	_, err = f.run(t, biz.MonitorConvergeTask)
	require.NoError(t, err)
	require.Equal(t, "NO_DNS_TARGET", f.target(t).DNSStatus)
	m501NoDNS(t, f.line, c)
}
