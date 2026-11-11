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

// Uses the owned daily DNS runtime. No fixture, account or provider endpoint is
// registered in the API; the real task process consumes the outbox from OpenTx.
func TestM502SeedBrowserPackages(t *testing.T) {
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
	require.Zero(t, c.UserPackage.Query().CountX(ctx), "seed only fresh package data")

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
	root, err := c.RootDomain.Query().Where(rootdomain.DomainEQ("example.co.uk")).Only(ctx)
	var rootID uint64
	if ent.IsNotFound(err) {
		account, err := dns.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{
			Name: trans.Ptr("FAKE M502 DNS"), Provider: trans.Ptr("cloudflare"),
			CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_M502_BROWSER")), Ttl: trans.Ptr(uint32(600)),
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
	area := c.Area.Create().SetName("FAKE M502 browser area").SetEnabled(true).SaveX(ctx)
	member := c.Node.Create().SetName("FAKE M502 browser member").SetMainIP("192.0.2.92").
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
		Name: trans.Ptr("FAKE M502 browser line"), ResolveLabel: trans.Ptr("m502-primary"), AreaId: &area.ID,
	}})
	require.NoError(t, err)
	_, err = lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{
		Id: line.Id, Revision: line.Revision, Members: []*pb.LineMemberInput{m403Input(member, "DEFAULT", false)},
	})
	require.NoError(t, err)
	group, err := catalog.CreateGroup(ctx, &pb.CreatePackageGroupRequest{Data: &pb.PackageGroup{Name: trans.Ptr("FAKE M502 browser group")}})
	require.NoError(t, err)
	plan, err := catalog.CreatePlan(ctx, &pb.CreatePackagePlanRequest{Data: &pb.PackagePlan{
		Name: trans.Ptr("FAKE M502 plan"), GroupId: &group.Id, AreaId: &area.ID, LineGroupId: &line.Id, RootDomainId: &rootID,
		Enabled: trans.Ptr(true), SaleScope: trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC),
		TrafficQuotaBytes: trans.Ptr(int64(9007199254740993)), PriceMonth: trans.Ptr("7.25"),
	}})
	require.NoError(t, err)
	for _, item := range []struct{ username, label string }{
		{"m207-overview-a", "FAKE M502 sold A"},
		{"m207-overview-b", "FAKE M502 sold B"},
	} {
		owner := c.User.Query().Where(user.UsernameEQ(item.username)).OnlyX(ctx)
		require.NoError(t, nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			_, err := dns.PackageDNS.OpenTx(ctx, tx, UserPackageOpening{
				UserID: owner.ID, PlanID: plan.Id, Name: item.label, Duration: time.Hour,
			})
			return err
		}))
	}
	_, err = catalog.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{
		Id: plan.Id, Revision: plan.Revision,
		Data:       &pb.PackagePlan{TrafficQuotaBytes: trans.Ptr(int64(12345)), PriceMonth: trans.Ptr("12.50"), Waf: trans.Ptr(true)},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"traffic_quota_bytes", "price_month", "waf"}},
	})
	require.NoError(t, err)
}
