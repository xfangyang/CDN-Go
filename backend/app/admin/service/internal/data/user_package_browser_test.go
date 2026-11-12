//go:build integration && m402_review

package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/rootdomain"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/monitorproto"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

type browserPackageCatalog struct {
	ctx     context.Context
	client  *ent.Client
	nodes   *NodeRepo
	dns     *DNSRepo
	catalog *PackageRepo
	plan    *pb.PackagePlan
}

// Use the owned daily DNS runtime. Tests seed their own plan and line so
// unrelated browser flows can share the same isolated task process.
func seedBrowserPackageCatalog(t *testing.T, scenario, ip string) browserPackageCatalog {
	t.Helper()
	path := os.Getenv("CDN_M402_UI_DEPENDENCIES")
	if path == "" {
		t.Skip("requires the current isolated DNS browser fixture")
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var runtime m402BrowserDependencies
	require.NoError(t, json.Unmarshal(raw, &runtime))
	clear(raw)
	require.NoError(t, validateM402DailyBrowserDependencies(runtime, inspectM402BrowserContainer))
	target, err := url.Parse(runtime.StubURL)
	require.NoError(t, err)
	keys, err := crypto.LoadKeyringFile(runtime.KeyFile)
	require.NoError(t, err)
	db, err := sql.Open("pgx", runtime.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := appViewer.NewSystemViewerContext(t.Context())

	nodes := NewNodeRepo(c, "postgres", nil)
	system := NewSystemRepo(&CustomerRepo{client: c, driver: "postgres", secrets: keys, Now: nodes.Now})
	dns := NewDNSRepo(nodes, system, keys)
	dns.BuildProvider = func(conf dnsprovider.Config) (dnsprovider.Provider, error) {
		require.Equal(t, "cloudflare", conf.Provider)
		require.True(t, strings.HasPrefix(conf.Credentials["api_token"], "FAKE_M402_"), "only fixture DNS accounts may be used")
		conf.HTTPClient = &http.Client{Transport: m402LoopbackTransport{target: target}}
		return dnsprovider.New(conf)
	}
	lines := NewLineGroupRepo(dns)
	lines.References = NewPackageLineReferences(dns)
	lines.Monitors = NewMonitorRepo(nodes, system, lines)
	lines.MonitorAvailability = lines.Monitors.RouteAvailable
	dns.References = append(dns.References, lines)
	dns.PackageDNS = NewUserPackageRepo(dns, lines)
	catalog := NewPackageRepo(lines)
	label := "FAKE " + scenario
	root, err := c.RootDomain.Query().Where(rootdomain.DomainEQ("example.co.uk")).Only(ctx)
	var rootID uint64
	if ent.IsNotFound(err) {
		account, err := dns.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{
			Name: trans.Ptr(label + " DNS"), Provider: trans.Ptr("cloudflare"),
			CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_" + scenario + "_BROWSER")), Ttl: trans.Ptr(uint32(600)),
		}})
		require.NoError(t, err)
		domain, err := dns.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{
			Domain: trans.Ptr("example.co.uk"), DnsAccountId: &account.Id,
		}})
		require.NoError(t, err)
		rootID = domain.Id
	} else {
		require.NoError(t, err)
		rootID = root.ID
	}
	area := c.Area.Create().SetName(label + " browser area").SetEnabled(true).SaveX(ctx)
	member := c.Node.Create().SetName(label + " browser member").SetMainIP(ip).
		SetAreaID(area.ID).SetType(node.TypeL1).SetStatus(node.StatusENABLED).SaveX(ctx)
	credentials := bytes.Repeat([]byte{82}, 32)
	defer clear(credentials)
	sealed, err := keys.Seal(biz.NodeAgentCredentialAAD(member.ID), credentials)
	require.NoError(t, err)
	require.NoError(t, c.NodeAgent.Create().SetNodeID(member.ID).SetInstallationID(uuid.NewString()).
		SetRegistrationRequestID(uuid.NewString()).SetCredentialHash(monitorproto.CredentialHash(credentials)).
		SetCredentialCiphertext(sealed).SetAgentVersion("1.0.0-test-only").SetOpenrestyVersion("1.29.9.1").
		SetCapabilities([]string{"config-v1"}).SetSupportedSchemaVersions([]uint32{1}).SetReportedIps([]string{member.MainIP}).
		SetOs("test-only").SetArch("amd64").Exec(ctx))
	line, err := lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{
		Name: trans.Ptr(label + " browser line"), ResolveLabel: trans.Ptr(strings.ToLower(scenario) + "-primary"), AreaId: &area.ID,
	}})
	require.NoError(t, err)
	_, err = lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{
		Id: line.Id, Revision: line.Revision, Members: []*pb.LineMemberInput{m403Input(member, "DEFAULT", false)},
	})
	require.NoError(t, err)
	group, err := catalog.CreateGroup(ctx, &pb.CreatePackageGroupRequest{Data: &pb.PackageGroup{Name: trans.Ptr(label + " browser group")}})
	require.NoError(t, err)
	plan, err := catalog.CreatePlan(ctx, &pb.CreatePackagePlanRequest{Data: &pb.PackagePlan{
		Name: trans.Ptr(label + " plan"), GroupId: &group.Id, AreaId: &area.ID, LineGroupId: &line.Id, RootDomainId: &rootID,
		Enabled: trans.Ptr(true), SaleScope: trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC),
		TrafficQuotaBytes: trans.Ptr(int64(9007199254740993)), PriceMonth: trans.Ptr("7.25"),
	}})
	require.NoError(t, err)
	return browserPackageCatalog{ctx: ctx, client: c, nodes: nodes, dns: dns, catalog: catalog, plan: plan}
}

// The real task process consumes the test-owned outbox from OpenTx.
func TestM502SeedBrowserPackages(t *testing.T) {
	fixture := seedBrowserPackageCatalog(t, "M502", "192.0.2.92")
	ctx, c, plan := fixture.ctx, fixture.client, fixture.plan
	require.Zero(t, c.UserPackage.Query().Where(userpackage.NameHasPrefix("FAKE M502 ")).CountX(ctx), "seed only fresh M5-02 package data")
	for _, item := range []struct{ username, label string }{
		{"m207-overview-a", "FAKE M502 sold A"},
		{"m207-overview-b", "FAKE M502 sold B"},
	} {
		owner := c.User.Query().Where(user.UsernameEQ(item.username)).OnlyX(ctx)
		require.NoError(t, fixture.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			_, err := fixture.dns.PackageDNS.OpenTx(ctx, tx, UserPackageOpening{
				UserID: owner.ID, PlanID: plan.Id, Name: item.label, Duration: time.Hour,
			})
			return err
		}))
	}
	_, err := fixture.catalog.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{
		Id: plan.Id, Revision: plan.Revision,
		Data:       &pb.PackagePlan{TrafficQuotaBytes: trans.Ptr(int64(12345)), PriceMonth: trans.Ptr("12.50"), Waf: trans.Ptr(true)},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"traffic_quota_bytes", "price_month", "waf"}},
	})
	require.NoError(t, err)
}

// R-FIN-05 and U-076: all sold rows for this scenario must come from the actual
// assignment request. Only the enabled catalog with a single public price is seeded.
func TestM506SeedBrowserPackagePlan(t *testing.T) {
	fixture := seedBrowserPackageCatalog(t, "M506", "192.0.2.96")
	require.Zero(t, fixture.client.UserPackage.Query().Where(userpackage.PlanIDEQ(fixture.plan.Id)).CountX(fixture.ctx))
}

// Seed only a synthetic offer so the user's browser creates every sold row.
func TestM509SeedBrowserPackagePlan(t *testing.T) {
	fixture := seedBrowserPackageCatalog(t, "M509", "192.0.2.99")
	require.Zero(t, fixture.client.UserPackage.Query().Where(userpackage.PlanIDEQ(fixture.plan.Id)).CountX(fixture.ctx))
}

// 建立具有精确月额度的合成套餐供浏览器验证用量调整（U-078、R-PKG-10）。
// Seed an active package at the catalog's exact byte quota for the Chromium adjustments.
func TestM507SeedBrowserPackage(t *testing.T) {
	fixture := seedBrowserPackageCatalog(t, "M507", "192.0.2.97")
	ctx, c := fixture.ctx, fixture.client
	const name = "FAKE M507 sold"
	require.Zero(t, c.UserPackage.Query().Where(userpackage.NameEQ(name)).CountX(ctx))
	owner := c.User.Query().Where(user.UsernameEQ("m207-overview-a")).OnlyX(ctx)
	require.NoError(t, fixture.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, err := fixture.dns.PackageDNS.OpenTx(ctx, tx, UserPackageOpening{
			UserID: owner.ID, PlanID: fixture.plan.Id, Name: name, Duration: time.Hour,
		})
		return err
	}))
}
