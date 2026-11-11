//go:build integration

package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/dnsprovider"
	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

type m502BoundaryDriver struct {
	*m404CommitBoundaryDriver
	db *sql.DB
}

func (d m502BoundaryDriver) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.db.QueryContext(ctx, query, args...)
}

type m502Fixture struct {
	*m403Fixture
	c        *ent.Client
	repo     *UserPackageRepo
	catalog  *PackageRepo
	plan     *pb.PackagePlan
	backup   *pb.LineGroup
	boundary *m404CommitBoundaryDriver
}

func newM502(t *testing.T) *m502Fixture {
	t.Helper()
	db, _ := migrationStartupPostgres(t)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Check(t.Context(), db))
	driver := &m404CommitBoundaryDriver{Driver: entsql.OpenDB(dialect.Postgres, db)}
	c := ent.NewClient(ent.Driver(m502BoundaryDriver{m404CommitBoundaryDriver: driver, db: db}))
	f := newM403(t, c, "postgres")
	catalog := m501Repo(f)
	repo := NewUserPackageRepo(f.dns.repo, f.lines)
	f.dns.repo.PackageDNS = repo
	repo.zone = time.FixedZone("fixture-deployment", 8*60*60)
	f.dns.now = time.Now().UTC().Truncate(time.Millisecond)
	f.save(t, m403Input(f.nodes[0], "DEFAULT", false))
	backup, err := f.lines.Create(f.dns.ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{
		Name: trans.Ptr("FAKE M502 backup"), AreaId: f.group.AreaId,
	}})
	require.NoError(t, err)
	_, err = f.lines.SaveMembers(f.dns.ctx, &pb.SaveLineMembersRequest{
		Id: backup.Id, Revision: backup.Revision,
		Members: []*pb.LineMemberInput{m403Input(f.nodes[1], "DEFAULT", false)},
	})
	require.NoError(t, err)
	group := m501Group(t, catalog, f, "FAKE M502 group")
	q := m501Plan(f, group.Id)
	q.Data.BackupLineGroupId = &backup.Id
	q.Data.SaleScope = trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC)
	q.Data.Name = trans.Ptr("FAKE M502 plan")
	plan, err := catalog.CreatePlan(f.dns.ctx, q)
	require.NoError(t, err)
	customers, err := c.UserGroup.Create().SetName("FAKE M502 customers").Save(f.dns.ctx)
	require.NoError(t, err)
	for _, id := range []uint64{2101, 2102} {
		require.NoError(t, c.CustomerProfile.Create().SetUserID(id).SetUserGroupID(customers.ID).Exec(f.dns.ctx))
	}
	return &m502Fixture{m403Fixture: f, c: c, repo: repo, catalog: catalog, plan: plan, backup: backup, boundary: driver}
}

func (f *m502Fixture) open(t *testing.T, who uint32, duration time.Duration) *ent.UserPackage {
	t.Helper()
	var p *ent.UserPackage
	require.NoError(t, f.dns.repo.Nodes.transaction(f.dns.ctx, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		p, err = f.repo.OpenTx(ctx, tx, UserPackageOpening{UserID: who, PlanID: f.plan.Id, Duration: duration})
		return err
	}))
	return p
}

func (f *m502Fixture) renew(t *testing.T, id uint64, duration time.Duration) *ent.UserPackage {
	t.Helper()
	var p *ent.UserPackage
	require.NoError(t, f.dns.repo.Nodes.transaction(f.dns.ctx, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		p, err = f.repo.ExtendTx(ctx, tx, id, duration)
		return err
	}))
	return p
}

func (f *m502Fixture) runPackageJob(t *testing.T, action string, id, epoch uint64) error {
	t.Helper()
	job, err := f.dns.repo.System.ClaimTask(f.dns.ctx, f.dns.now, []string{biz.PackageDNSJob})
	require.NoError(t, err)
	require.NotNil(t, job)
	row := f.c.Outbox.GetX(f.dns.ctx, job.ID)
	require.Equal(t, packageDNSKey(id, epoch, action), row.EventKey)
	err = f.repo.ExecuteDNS(f.dns.ctx, job)
	reason := ""
	var cancelled *biz.TaskCancellation
	if errors.As(err, &cancelled) {
		reason = cancelled.Reason
	}
	require.NoError(t, f.dns.repo.System.FinishTask(f.dns.ctx, job, f.dns.now, err, reason))
	return err
}

func (f *m502Fixture) cname(t *testing.T, p *ent.UserPackage) *ent.DNSRecordState {
	t.Helper()
	s, err := f.c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyEQ(packageCNAMEKey(p.ID))).Only(f.dns.ctx)
	require.NoError(t, err)
	return s
}

func (f *m502Fixture) publish(t *testing.T, p *ent.UserPackage) {
	t.Helper()
	require.ErrorAs(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch), new(*biz.TaskDeferred))
	f.drain(t)
	f.dns.now = f.dns.now.Add(5 * time.Second)
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch))
	f.drain(t)
}

// R-PKG-02/03, R-PKG-04, U-066: rollback covers both the snapshot and intent;
// edits and selected sync never change ownership, term, prices or DNS identity.
func TestM502PostgresSnapshotIsolation(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	m501NoDNS(t, f.m403Fixture, f.c)
	marker := errors.New("test-only transaction rollback")
	err := f.dns.repo.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, err := f.repo.OpenTx(ctx, tx, UserPackageOpening{UserID: 2101, PlanID: f.plan.Id, Duration: time.Hour})
		if err != nil {
			return err
		}
		return marker
	})
	require.ErrorIs(t, err, marker)
	require.Zero(t, f.c.UserPackage.Query().CountX(ctx))
	require.Zero(t, f.c.Outbox.Query().Where(outbox.TypeEQ(biz.PackageDNSJob)).CountX(ctx))
	p := f.open(t, 2101, time.Hour)
	require.Regexp(t, "^[a-z0-9]{12}$", p.CnameLabel)
	require.Equal(t, p.CnameLabel+"."+f.dns.root.GetDomain(), p.CnameFqdn)
	require.Equal(t, biz.PackageMonthStart(f.dns.now, f.repo.zone), p.CurrentMonthStart)
	require.NotEqual(t, p.CnameLabel, f.open(t, 2102, time.Hour).CnameLabel)
	require.Equal(t, 2, f.c.Outbox.Query().Where(outbox.TypeEQ(biz.PackageDNSJob)).CountX(ctx))
	m501NoDNS(t, f.m403Fixture, f.c)
	_, err = f.lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{
		Name: trans.Ptr("FAKE reserved label"), AreaId: f.group.AreaId, ResolveLabel: &p.CnameLabel,
	}})
	require.Error(t, err)
	primary, err := f.lines.References.PublishingRoots(ctx, f.c, f.group.Id)
	require.NoError(t, err)
	require.Equal(t, []uint64{p.RootDomainID}, primary)
	backup, err := f.lines.References.PublishingRoots(ctx, f.c, f.backup.Id)
	require.NoError(t, err)
	require.Empty(t, backup)
	// Keep the sold binding protected independently of the original plan.
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).ClearBackupLineGroupID().Exec(ctx))
	backupRow := f.c.LineGroup.GetX(ctx, f.backup.Id)
	require.Error(t, f.lines.Delete(ctx, backupRow.ID, backupRow.Revision))
	require.Error(t, f.dns.repo.DeleteRoot(ctx, p.RootDomainID))
	require.Error(t, f.dns.repo.DeleteAccount(ctx, p.DNSAccountID))

	_, err = f.catalog.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{
		Id: f.plan.Id, Revision: f.plan.Revision, Data: &pb.PackagePlan{
			PriceMonth: trans.Ptr("37.125001"), TrafficQuotaBytes: trans.Ptr(int64(77)), Waf: trans.Ptr(true), Http3: trans.Ptr(true),
		}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"price_month", "traffic_quota_bytes", "waf", "http3"}},
	})
	require.NoError(t, err)
	owned, err := f.repo.GetOwned(ctx, 2101, p.ID)
	require.NoError(t, err)
	require.Equal(t, "99999999999999.000001", owned.Snapshot.GetPriceMonth())
	require.Equal(t, int64(9007199254740993), owned.Snapshot.TrafficQuotaBytes)
	require.False(t, owned.Snapshot.Waf)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_PENDING, owned.DnsStatus)
	_, err = f.repo.GetOwned(ctx, 2102, p.ID)
	require.EqualValues(t, 404, kerrors.Code(err))
	list, err := f.repo.ListOwned(ctx, 2101, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, p.ID, list.Items[0].Id)
	_, err = f.repo.ListOwned(ctx, 2101, &paging.PagingRequest{NoPaging: trans.Ptr(true)})
	require.Error(t, err)
	_, err = f.repo.ListOwned(ctx, 2101, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Filter{Filter: `{"userId":"2102"}`}})
	require.Error(t, err)
	require.NotContains(t, protojson.Format(owned), "lineGroupId")
	require.NotContains(t, protojson.Format(owned), "dnsAccountId")
	filter := fmt.Sprintf(`{"planId":"%d","userId":"2101","cnameFqdn__contains":"%s"}`, p.PlanID, p.CnameLabel[:6])
	adminList, err := f.repo.List(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: filter}})
	require.NoError(t, err)
	require.EqualValues(t, 1, adminList.Total)
	require.Equal(t, p.ID, adminList.Items[0].Package.Id)

	sync := &pb.SyncUserPackageRequest{Id: p.ID, Revision: p.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"traffic_quota_bytes", "price_month"}}}
	_, err = f.repo.Sync(ctx, sync)
	require.Error(t, err)
	sync.UpdateMask.Paths = []string{"traffic_quota_bytes", "waf"}
	result, err := f.repo.Sync(ctx, sync)
	require.NoError(t, err)
	require.Equal(t, int64(77), result.Package.Snapshot.TrafficQuotaBytes)
	require.True(t, result.Package.Snapshot.Waf)
	require.False(t, result.Package.Snapshot.Http3)
	require.Equal(t, owned.Snapshot.GetPriceMonth(), result.Package.Snapshot.GetPriceMonth())
	require.Equal(t, p.CnameFqdn, result.Package.CnameFqdn)
	require.Equal(t, owned.ExpiresAt.AsTime(), result.Package.ExpiresAt.AsTime())
	require.Equal(t, p.BackupLineGroupID, result.BackupLineGroupId)
	_, err = f.repo.Sync(ctx, sync)
	require.EqualValues(t, 409, kerrors.Code(err))
	m501NoDNS(t, f.m403Fixture, f.c)
}

// R-PKG-02/R-DNS-07/U-057: failed A readback cannot publish CNAME. A restarted
// orchestrator resumes from durable facts; uncertain CNAME creation only reads
// back in grace and must be explicitly confirmed before cleanup can delete it.
func TestM502PostgresReadbackAndUncertainCreation(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	p := f.open(t, 2101, time.Hour)
	require.ErrorAs(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch), new(*biz.TaskDeferred))
	require.Equal(t, 1, f.c.DNSRecordState.Query().CountX(ctx))
	f.dns.provider.loseCreate = true
	lineJob := f.dns.claim(t)
	require.Error(t, f.dns.run(t, lineJob))
	require.Equal(t, 1, f.dns.provider.creates)
	f.dns.now = f.dns.now.Add(5 * time.Second)
	f.repo = NewUserPackageRepo(f.dns.repo, f.lines)
	f.dns.repo.PackageDNS = f.repo
	require.ErrorAs(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch), new(*biz.TaskDeferred))
	require.Equal(t, 1, f.c.DNSRecordState.Query().CountX(ctx))
	line := f.c.DNSRecordState.Query().OnlyX(ctx)
	m502Confirm(t, f, line.ID, "native-1")
	f.dns.now = f.dns.now.Add(5 * time.Second)
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch))
	// Current PG readback is necessary; the effect guard also checks the
	// exact native A again before it can create a CNAME.
	nativeA := f.dns.provider.rows["native-1"]
	delete(f.dns.provider.rows, "native-1")
	job := f.dns.claim(t)
	require.ErrorAs(t, f.dns.run(t, job), new(*biz.TaskDeferred))
	require.Zero(t, f.cname(t, p).IntentGeneration)
	require.Equal(t, 1, f.dns.provider.creates)
	f.dns.provider.rows["native-1"] = nativeA
	f.dns.now = f.dns.now.Add(5 * time.Second)
	cnameJob := f.dns.claim(t)
	f.dns.provider.loseCreate = true
	require.Error(t, f.dns.run(t, cnameJob))
	cname := f.cname(t, p)
	require.Empty(t, cname.ProviderRecordID)
	require.NotZero(t, cname.IntentGeneration)
	require.Equal(t, p.LineFqdn, f.dns.provider.rows["native-2"].Values[0])

	f.dns.now = p.ExpiresAt
	require.NoError(t, f.repo.SweepExpiry(ctx))
	f.drainUncertainReadback(t, cnameJob.ID)
	m502Confirm(t, f, cname.ID, "native-2")
	require.Zero(t, f.dns.provider.updates)
	require.Equal(t, 2, f.dns.provider.creates)
	require.Zero(t, f.dns.provider.deletes)
	require.NotEmpty(t, f.cname(t, p).ProviderRecordID)
	f.dns.now = p.CnameDeleteAfter
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, p.ID, p.DNSEpoch))
	f.drain(t)
	require.Equal(t, 1, f.dns.provider.deletes)
	require.Contains(t, f.dns.provider.rows, "native-1", "shared A remains")
	require.NotContains(t, f.dns.provider.rows, "native-2")
	require.Zero(t, f.cname(t, p).IntentGeneration)
}

func (f *m502Fixture) drainUncertainReadback(t *testing.T, expected uint64) {
	t.Helper()
	// Any earlier confirmed A retry is harmless and completes without a write.
	for range 4 {
		job := f.dns.claim(t)
		err := f.dns.run(t, job)
		if job.ID == expected {
			require.Error(t, err)
			return
		}
		require.NoError(t, err)
	}
	t.Fatal("missing uncertain readback task")
}

func m502Confirm(t *testing.T, f *m502Fixture, stateID uint64, native string) {
	t.Helper()
	q, err := f.dns.repo.PreviewOwnership(f.dns.ctx, &pb.PreviewDNSOwnershipRequest{Id: stateID, ProviderRecordId: native})
	require.NoError(t, err)
	_, err = f.dns.repo.ConfirmOwnership(f.dns.ctx, &pb.ConfirmDNSOwnershipRequest{
		Id: stateID, ProviderRecordId: native, ExpectedGeneration: q.ExpectedGeneration,
		IntentGeneration: q.IntentGeneration, ObjectDigest: q.ObjectDigest, Confirmed: true,
	}, 88)
	require.NoError(t, err)
}

// R-PKG-06/U-068 and R-CFG-02: minute expiry projects to both primary and
// backup; admin enable clears only its own reason, preserving native DNS and resource locks.
func TestM502PostgresExpiryAndProjection(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	p := f.open(t, 2101, time.Hour)
	f.publish(t, p)
	before := f.cname(t, p)
	require.Equal(t, "native-2", before.ProviderRecordID)
	require.Equal(t, before.ReadbackGeneration, before.DesiredGeneration)
	require.NoError(t, f.c.UserPackage.UpdateOneID(p.ID).SetUsedBytes(9007199254740993).SetDisableReasons([]string{"ARREARS", "TRAFFIC_EXHAUSTED"}).Exec(ctx))
	_, err := f.repo.SetAdminDisabled(ctx, &pb.ChangeUserPackageStatusRequest{Id: p.ID, Revision: p.Revision}, true, 88)
	require.Error(t, err)
	off, err := f.repo.SetAdminDisabled(ctx, &pb.ChangeUserPackageStatusRequest{Id: p.ID, Revision: p.Revision, Note: "FAKE maintenance"}, true, 88)
	require.NoError(t, err)
	require.Equal(t, "FAKE maintenance", off.AdminStopNote)
	require.Equal(t, before.TaskID, f.cname(t, p).TaskID)

	// A test-only resource uses the production projection in the config snapshot path.
	configs := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, nil)
	configs.Sources = append(configs.Sources, m502ResourceSource{pkg: p, now: f.dns.repo.Nodes.Now})
	snapshot := func(n *ent.Node) []string {
		t.Helper()
		bundle, _, err := configs.snapshotInputs(ctx, f.c, n, configbundle.Keys{})
		require.NoError(t, err)
		if len(bundle.Sites) == 0 {
			require.Empty(t, bundle.Streams)
			return nil
		}
		require.Len(t, bundle.Streams, 1)
		site, err := configbundle.ParseSite(bundle.Sites[0])
		require.NoError(t, err)
		stream, err := configbundle.ParseStream(bundle.Streams[0])
		require.NoError(t, err)
		require.True(t, stream.Disabled)
		return site.DisableReasons
	}
	require.Equal(t, []string{"ADMIN_LOCK", "ARREARS", "TRAFFIC_EXHAUSTED", "USER"}, snapshot(f.nodes[0]))
	require.Equal(t, snapshot(f.nodes[0]), snapshot(f.nodes[1]))
	require.Nil(t, snapshot(f.nodes[2]))
	f.dns.now = p.ExpiresAt
	require.NoError(t, f.repo.SweepExpiry(ctx))
	require.NoError(t, f.repo.SweepExpiry(ctx))
	expiry := f.c.ChangeOutbox.Query().Where(changeoutbox.ReasonEQ("PACKAGE_EXPIRED")).OnlyX(ctx)
	require.ElementsMatch(t, []uint64{f.nodes[0].ID, f.nodes[1].ID}, expiry.NodeIds)
	row := f.c.UserPackage.GetX(ctx, p.ID)
	require.Equal(t, "EXPIRED", string(row.Status))
	require.Equal(t, []string{"ADMIN_LOCK", "ARREARS", "PACKAGE_EXPIRED", "TRAFFIC_EXHAUSTED", "USER"}, snapshot(f.nodes[0]))
	on, err := f.repo.SetAdminDisabled(ctx, &pb.ChangeUserPackageStatusRequest{Id: p.ID, Revision: row.Revision}, false, 89)
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_EXPIRED, on.Package.Status)
	require.Equal(t, []string{"ADMIN_LOCK", "ARREARS", "PACKAGE_EXPIRED", "TRAFFIC_EXHAUSTED", "USER"}, snapshot(f.nodes[1]))
	row = f.c.UserPackage.GetX(ctx, p.ID)
	var audit []packageAdminAction
	require.NoError(t, json.Unmarshal(row.AdminActionsJSON, &audit))
	require.Len(t, audit, 2)
	require.EqualValues(t, 88, audit[0].ActorID)
	require.Equal(t, "FAKE maintenance", audit[0].Note)
	require.EqualValues(t, 89, audit[1].ActorID)
	require.False(t, audit[1].Disabled)
	require.Equal(t, before.DesiredGeneration, f.cname(t, p).DesiredGeneration)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_RETAINED, on.Package.DnsStatus)

	f.dns.now = p.CnameDeleteAfter.Add(-time.Millisecond)
	job, err := f.dns.repo.System.ClaimTask(ctx, f.dns.now, []string{biz.PackageDNSJob})
	require.NoError(t, err)
	require.Nil(t, job)
	require.Zero(t, f.dns.provider.deletes)
	f.dns.now = p.CnameDeleteAfter
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, p.ID, p.DNSEpoch))
	f.drain(t)
	require.Equal(t, 1, f.dns.provider.deletes)
	require.Len(t, f.dns.provider.rows, 1)
	require.Equal(t, "A", f.dns.provider.rows["native-1"].Type)
	removed, err := f.repo.Get(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_REMOVED, removed.Package.DnsStatus)

	renewed := f.renew(t, p.ID, time.Hour)
	require.True(t, renewed.ExpiresAt.Equal(f.dns.now.Add(time.Hour)))
	require.Equal(t, p.CnameFqdn, renewed.CnameFqdn)
	require.EqualValues(t, 9007199254740993, renewed.UsedBytes)
	require.Equal(t, []string{"ARREARS", "TRAFFIC_EXHAUSTED"}, renewed.DisableReasons)
	require.Equal(t, []string{"ADMIN_LOCK", "ARREARS", "TRAFFIC_EXHAUSTED", "USER"}, snapshot(f.nodes[1]))
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, p.ID, renewed.DNSEpoch))
	f.drain(t)
	require.Equal(t, 1, f.dns.provider.deletes)
	require.Equal(t, p.CnameFqdn, f.dns.provider.rows["native-3"].Name)
	require.Equal(t, p.LineFqdn, f.dns.provider.rows["native-3"].Values[0])
	require.Greater(t, f.cname(t, p).DesiredGeneration, before.DesiredGeneration)
}

type m502ResourceSource struct {
	pkg *ent.UserPackage
	now func() time.Time
}

func (s m502ResourceSource) Snapshot(ctx context.Context, c *ent.Client, b *configbundle.Bundle) ([]string, error) {
	nodeID, err := strconv.ParseUint(b.Node.ID, 10, 64)
	if err != nil {
		return nil, err
	}
	placed, reasons, err := UserPackageConfig(ctx, c, nodeID, s.pkg.ID, uint32(s.pkg.UserID), []string{"ADMIN_LOCK", "USER"}, s.now())
	if err != nil || !placed {
		return nil, err
	}
	owner, pkg := strconv.FormatUint(s.pkg.UserID, 10), strconv.FormatUint(s.pkg.ID, 10)
	site, err := json.Marshal(configbundle.SitePolicy{
		ID: "1", UserID: owner, UserPackageID: pkg, Hosts: []string{"package-fixture.example.test"},
		HTTPPorts: []int{80}, HTTPSPorts: []int{}, DisableReasons: reasons,
		LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4},
	})
	if err != nil {
		return nil, err
	}
	stream, err := json.Marshal(configbundle.StreamPolicy{
		ID: "2", UserID: owner, UserPackageID: pkg,
		Listens: []configbundle.StreamListen{{Port: 8023, Protocol: "TCP"}}, Disabled: len(reasons) > 0,
	})
	if err != nil {
		return nil, err
	}
	b.Sites = append(b.Sites, site)
	b.Streams = append(b.Streams, stream)
	return nil, nil
}

// R-DNS-07/U-068: wall clock and renewal can change between the durable intent
// commit and the external effect; both stale operations are proven unattempted.
func TestM502PostgresEffectFences(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	p := f.open(t, 2101, time.Hour)
	require.ErrorAs(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch), new(*biz.TaskDeferred))
	f.drain(t)
	f.dns.now = f.dns.now.Add(5 * time.Second)
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch))
	cname := f.cname(t, p)
	armed := false
	var interleave func()
	f.c.DNSRecordState.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			v, err := next.Mutate(ctx, m)
			value, ok := m.Field("intent_generation")
			if err == nil && interleave != nil && ok && value != uint64(0) {
				armed = true
				f.boundary.afterCommit = interleave
				interleave = nil
			}
			return v, err
		})
	})
	f.dns.now = p.ExpiresAt.Add(-time.Millisecond)
	interleave = func() { f.dns.now = p.ExpiresAt }
	job := f.dns.claim(t)
	require.Equal(t, cname.TaskID, job.ID)
	err := f.dns.run(t, job)
	var stop *biz.TaskCancellation
	require.ErrorAs(t, err, &stop)
	require.Equal(t, "PACKAGE_CNAME_EXPIRED", stop.Reason)
	require.True(t, armed)
	require.Equal(t, 1, f.dns.provider.creates)
	require.Zero(t, f.cname(t, p).IntentGeneration)
	rows, err := f.dns.repo.reconcileRows(ctx, f.c, p.RootDomainID)
	require.NoError(t, err)
	found := false
	for _, row := range rows {
		if row.item.Fqdn == p.CnameFqdn {
			found = true
			require.Equal(t, "PACKAGE_CNAME_EXPIRED", row.item.BlockedReason)
			require.Empty(t, row.item.AllowedAction)
			_, err = f.dns.repo.ApplyReconcile(ctx, &pb.ApplyDNSReconcileRequest{
				RootDomainId: p.RootDomainID, RowKey: row.item.RowKey,
				ObjectDigest: row.item.ObjectDigest, Action: "ADD", Confirmed: true,
			}, 88)
			require.Error(t, err)
		}
	}
	require.True(t, found, "managed CNAME has a visible blocked repair")
	require.NoError(t, f.repo.SweepExpiry(ctx))
	f.dns.now = p.CnameDeleteAfter
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, p.ID, p.DNSEpoch))
	require.Zero(t, f.dns.provider.deletes)
	p = f.renew(t, p.ID, time.Hour)
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch))
	f.drain(t)
	cname = f.cname(t, p)
	require.Equal(t, "native-2", cname.ProviderRecordID)

	f.dns.now = p.CnameDeleteAfter
	require.NoError(t, f.repo.SweepExpiry(ctx))
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, p.ID, p.DNSEpoch))
	var renewed *ent.UserPackage
	armed = false
	interleave = func() { renewed = f.renew(t, p.ID, time.Hour) }
	job = f.dns.claim(t)
	err = f.dns.run(t, job)
	require.ErrorAs(t, err, &stop)
	require.Equal(t, "PACKAGE_DNS_SUPERSEDED", stop.Reason)
	require.True(t, armed)
	require.Zero(t, f.dns.provider.deletes)
	require.Contains(t, f.dns.provider.rows, cname.ProviderRecordID)
	require.Zero(t, f.cname(t, p).IntentGeneration)
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, p.ID, renewed.DNSEpoch))
	f.drain(t)
	require.Equal(t, cname.ProviderRecordID, f.cname(t, p).ProviderRecordID)
	require.Greater(t, f.cname(t, p).DesiredGeneration, cname.DesiredGeneration)
	require.Zero(t, f.dns.provider.deletes)
}

// U-068/R-DNS-04: a reserved name awaiting its A is not an orphan to delete.
func TestM502PostgresReservedNameAndWaiting(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	p := f.open(t, 2101, time.Hour)
	f.dns.provider.rows["foreign"] = dnsprovider.Record{
		ID: "foreign", ZoneID: "zone-1", Name: p.CnameFqdn, Type: "CNAME", Line: "DEFAULT",
		NativeLineID: "default", State: "ACTIVE", Enabled: true, Values: []string{"unrelated.example.co.uk"}, TTL: 600,
	}
	rows, err := f.dns.repo.reconcileRows(ctx, f.c, p.RootDomainID)
	require.NoError(t, err)
	require.Empty(t, rows)
	require.ErrorAs(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch), new(*biz.TaskDeferred))
	o := f.c.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSKey(p.ID, p.DNSEpoch, packageDNSPublish))).OnlyX(ctx)
	require.Nil(t, o.FirstFailedAt)
	require.Equal(t, outbox.StatusRETRY, o.Status)
	m := f.c.SystemTask.Query().Where(systemtask.IDEQ(o.ID)).OnlyX(ctx)
	require.Zero(t, m.Failures)
	f.dns.now = p.ExpiresAt
	require.ErrorAs(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch), new(*biz.TaskCancellation))
	require.NoError(t, f.repo.SweepExpiry(ctx))
	f.dns.now = p.CnameDeleteAfter
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, p.ID, p.DNSEpoch))
	require.Contains(t, f.dns.provider.rows, "foreign")
	require.Zero(t, f.dns.provider.deletes)
}

// M5-02 migration upgrades 0023, and a failure at the last index must roll
// back the table and all previous indexes without changing the existing plan.
func TestM502PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	source := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= "0024_" {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	hashes, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := hashes.MarshalText()
	require.NoError(t, err)
	source["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(source, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	f := newM403(t, c, "postgres")
	group := c.PackageGroup.Create().SetName("FAKE prior group").SaveX(f.dns.ctx)
	plan := c.PackagePlan.Create().SetName("FAKE prior plan").SetGroupID(group.ID).SetAreaID(f.nodes[0].AreaID).
		SetSaleScope("PUBLIC").SetLineGroupID(f.group.Id).SetRootDomainID(f.dns.root.Id).SaveX(f.dns.ctx)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE INDEX userpackage_user_id_id ON cdn_package_plan(id)")
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), "0024_user_package.sql")
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var partial bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_user_package') IS NOT NULL").Scan(&partial))
	require.False(t, partial)
	_, err = db.ExecContext(ctx, "DROP INDEX userpackage_user_id_id")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	require.Equal(t, plan.Name, c.PackagePlan.GetX(f.dns.ctx, plan.ID).Name)
	require.Zero(t, c.UserPackage.Query().CountX(f.dns.ctx))
}

// R-TASK-01/U-021 and R-PKG-02: a failed preparation stays visible and gets
// one successor; a dependency wait is not reported as an execution failure.
func TestM502PostgresOrchestrationRetry(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	p := f.open(t, 2101, 72*time.Hour)
	provider := f.dns.repo.BuildProvider
	f.dns.repo.BuildProvider = func(dnsprovider.Config) (dnsprovider.Provider, error) {
		return nil, &dnsprovider.Error{Kind: dnsprovider.Transport}
	}
	require.Error(t, f.runPackageJob(t, packageDNSPublish, p.ID, p.DNSEpoch))
	f.dns.now = f.dns.now.Add(24*time.Hour + time.Second)
	job, err := f.dns.repo.System.ClaimTask(ctx, f.dns.now, []string{biz.PackageDNSJob})
	require.NoError(t, err)
	require.Nil(t, job)
	failures, err := f.dns.repo.ListDNSFailures(ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, failures.Items, 1)
	failed := failures.Items[0]
	require.Equal(t, p.CnameFqdn, failed.Fqdn)
	require.Equal(t, "FAILED", failed.Task.Status)
	require.Equal(t, "PACKAGE_DNS_RETRY_DEADLINE", failed.Task.LastError)
	require.True(t, failed.Retryable)
	view, err := f.repo.Get(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, failed.Task.LastError, view.LastDnsError)
	rq := &pb.RetryDNSFailureRequest{Id: failed.Task.Id, Revision: failed.Task.Revision}
	next, err := f.dns.repo.RetryDNSFailure(ctx, rq)
	require.NoError(t, err)
	require.NotEqual(t, failed.Task.Id, next.Id)
	view, err = f.repo.Get(ctx, p.ID)
	require.NoError(t, err)
	require.Empty(t, view.LastDnsError, "the current attempt has not failed")
	_, err = f.dns.repo.RetryDNSFailure(ctx, rq)
	require.Error(t, err)
	require.Equal(t, outbox.StatusFAILED, f.c.Outbox.GetX(ctx, failed.Task.Id).Status)
	f.dns.repo.BuildProvider = provider
	job, err = f.dns.repo.System.ClaimTask(ctx, f.dns.now, []string{biz.PackageDNSJob})
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, next.Id, job.ID)
	err = f.repo.ExecuteDNS(ctx, job)
	require.ErrorAs(t, err, new(*biz.TaskDeferred))
	require.NoError(t, f.dns.repo.System.FinishTask(ctx, job, f.dns.now, err, ""))
	failures, err = f.dns.repo.ListDNSFailures(ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, failures.Items, 1)
	require.False(t, failures.Items[0].Retryable)
	f.drain(t)
	f.dns.now = f.dns.now.Add(5 * time.Second)
	job, err = f.dns.repo.System.ClaimTask(ctx, f.dns.now, []string{biz.PackageDNSJob})
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, next.Id, job.ID)
	require.NoError(t, f.repo.ExecuteDNS(ctx, job))
	require.NoError(t, f.dns.repo.System.FinishTask(ctx, job, f.dns.now, nil, ""))
	f.drain(t)
	s := f.cname(t, p)
	require.Equal(t, s.DesiredGeneration, s.ReadbackGeneration)
}
