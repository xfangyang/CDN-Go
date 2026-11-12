//go:build integration

package server

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2config"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/pkg/crypto"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/licenseproto"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	m509UsageBuyer     = "m207-overview-a"
	m509UsageOutsider  = "m207-overview-b"
	m509UsageL1Sampled = "FAKE M509 usage ingress A"
	m509UsageL1Peer    = "FAKE M509 usage ingress B"
	m509UsageL2        = "FAKE M509 usage internal L2"
	m509UsageZero      = "FAKE M509 usage zero"
	m509UsagePartial   = "FAKE M509 usage partial"
)

type m509UsageDependencies struct {
	DSN                  string `json:"dsn"`
	KeyFile              string `json:"keyFile"`
	OwnerFile            string `json:"ownerFile"`
	RunID                string `json:"runId"`
	CAFile               string `json:"caFile"`
	ESFile               string `json:"esFile"`
	ConfigSigningKeyFile string `json:"configSigningKeyFile"`
	CommunicationURL     string `json:"communicationURL"`
}

type m509UsageES struct {
	URL            string
	Username       string
	CAFile         string `json:"ca_file"`
	MasterPassword string `json:"master_password"`
}

type m509UsageBrowserPackage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type m509UsageBrowserNode struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}

type m509UsageHistoryPoint struct {
	StartAt      time.Time `json:"startAt"`
	BytesOut     string    `json:"bytesOut"`
	BodyBytesOut string    `json:"bodyBytesOut"`
}

type m509UsageBrowserFixture struct {
	RunID          string                  `json:"runId"`
	Buyer          string                  `json:"buyer"`
	Outsider       string                  `json:"outsider"`
	PartialNode    m509UsageBrowserNode    `json:"partialNode"`
	L2Node         m509UsageBrowserNode    `json:"l2Node"`
	ZeroPackage    m509UsageBrowserPackage `json:"zeroPackage"`
	PartialPackage m509UsageBrowserPackage `json:"partialPackage"`
	History        []m509UsageHistoryPoint `json:"history"`
}

// M5-09 / U-082 / U-083: synthetic placed packages exercise the running
// master's TLS/HMAC ingress and the browser's real PostgreSQL and ES queries.
func TestM509SeedBrowserPackageUsage(t *testing.T) {
	dependencyPath := os.Getenv("CDN_M509_USAGE_DEPENDENCIES")
	if dependencyPath == "" {
		t.Skip("requires the current isolated scoped-monitor browser fixture")
	}
	ctx, cancel := context.WithTimeout(appViewer.NewSystemViewerContext(t.Context()), time.Minute)
	defer cancel()
	fixturePath := os.Getenv("CDN_M509_USAGE_FIXTURE_JSON")
	require.True(t, filepath.IsAbs(fixturePath))
	mode := os.Getenv("CDN_M509_USAGE_FIXTURE_MODE")
	require.Contains(t, []string{"", "seed", "refresh"}, mode)
	deps, es := m509UsageLoadDependencies(t, ctx, dependencyPath)
	keyring, err := crypto.LoadKeyringFile(deps.KeyFile)
	require.NoError(t, err)
	db, err := sql.Open("pgx", deps.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	machine := m509UsageMachine{
		client: m509UsageMachineHTTP(t, deps.CAFile),
		base:   strings.TrimSuffix(deps.CommunicationURL, "/"),
		keys:   keyring,
	}
	if mode == "refresh" {
		var fixture m509UsageBrowserFixture
		m509UsageReadJSON(t, fixturePath, &fixture)
		require.Equal(t, deps.RunID, fixture.RunID)
		machine.refresh(t, ctx, client, fixture)
		return
	}

	signingKey, err := licenseproto.LoadSigningKey(deps.ConfigSigningKeyFile)
	require.NoError(t, err)
	defer clear(signingKey)
	now := time.Now().UTC()
	fixture := m509UsageSeedTopology(t, ctx, client, keyring, signingKey, deps.RunID, now)
	machine.apply(t, ctx, client, fixture, signingKey)

	index, err := esx.New(esx.Config{URL: es.URL, CAFile: es.CAFile, Username: es.Username, Password: es.MasterPassword})
	require.NoError(t, err)
	t.Cleanup(index.Close)
	fixture.History = m509UsageWriteHistory(t, ctx, client, index, fixture, now)
	machine.refresh(t, ctx, client, fixture)

	file, err := os.OpenFile(fixturePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	writeErr := json.NewEncoder(file).Encode(fixture)
	require.NoError(t, file.Close())
	require.NoError(t, writeErr)
}

func m509UsageReadJSON(t *testing.T, path string, dst any) {
	t.Helper()
	raw, err := crypto.ReadPrivateFile(path, 64<<10)
	require.NoError(t, err)
	defer clear(raw)
	require.NoError(t, json.Unmarshal(raw, dst))
}

func m509UsageLoadDependencies(t *testing.T, ctx context.Context, path string) (m509UsageDependencies, m509UsageES) {
	t.Helper()
	var deps m509UsageDependencies
	m509UsageReadJSON(t, path, &deps)
	runID := regexp.MustCompile(`^[a-f0-9]{24}$`)
	require.Regexp(t, runID, deps.RunID)
	dir := filepath.Dir(deps.OwnerFile)
	require.Equal(t, "browser-scoped-monitor-"+deps.RunID, filepath.Base(dir))
	require.Equal(t, filepath.Join(dir, "fixture-owner.json"), deps.OwnerFile)
	require.Equal(t, dir, filepath.Dir(path))
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(dir))
	require.Equal(t, dir, resolved)
	require.Equal(t, filepath.Join(dir, "master-test-only-keys.json"), deps.KeyFile)
	require.Equal(t, filepath.Join(dir, "master-test-only-config-signing.pem"), deps.ConfigSigningKeyFile)
	require.Equal(t, filepath.Join(dir, "es.json"), deps.ESFile)
	require.Equal(t, filepath.Join(dir, "test-only-browser-ca.pem"), deps.CAFile)

	var owner struct {
		RunID, ParentRunID, Suite, Directory, Database string
		Containers                                     []string
	}
	m509UsageReadJSON(t, deps.OwnerFile, &owner)
	require.Equal(t, deps.RunID, owner.RunID)
	require.Regexp(t, runID, owner.ParentRunID)
	require.Equal(t, "scoped-monitor", owner.Suite)
	require.Equal(t, dir, owner.Directory)
	require.Equal(t, "cdn_go_e2e_scoped_monitor", owner.Database)
	db, err := url.Parse(deps.DSN)
	require.True(t, err == nil && db.Scheme == "postgres" && db.Hostname() == "127.0.0.1" &&
		db.Port() != "" && db.Path == "/"+owner.Database && db.Fragment == "", "fixture database must be owned loopback PG")
	var es m509UsageES
	m509UsageReadJSON(t, deps.ESFile, &es)
	esURL := m509UsageLocalTLS(t, es.URL)
	require.Equal(t, filepath.Join(dir, "browser-es-ca.pem"), es.CAFile)
	require.Equal(t, "browser_master", es.Username)
	m509UsageLocalTLS(t, deps.CommunicationURL)

	for _, dependency := range []struct{ name, port, address string }{
		{"postgres", "5432/tcp", db.Host},
		{"browser-es", "9200/tcp", esURL.Host},
	} {
		name := "cdn-go-e2e-" + deps.RunID + "-" + dependency.name
		require.True(t, slices.Contains(owner.Containers, name), "fixture does not own its "+dependency.name)
		label, err := exec.CommandContext(ctx, "docker", "inspect", "--format", `{{index .Config.Labels "cdn-go.e2e.run"}}`, name).Output()
		require.NoError(t, err)
		require.Equal(t, deps.RunID, strings.TrimSpace(string(label)))
		address, err := exec.CommandContext(ctx, "docker", "port", name, dependency.port).Output()
		require.NoError(t, err)
		require.Equal(t, dependency.address, strings.TrimSpace(string(address)))
	}
	return deps, es
}

func m509UsageLocalTLS(t *testing.T, endpoint string) *url.URL {
	t.Helper()
	u, err := url.Parse(endpoint)
	require.True(t, err == nil && u.Scheme == "https" && u.Hostname() == "127.0.0.1" && u.Port() != "" &&
		u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == "", "fixture endpoint must be loopback HTTPS")
	return u
}

func m509UsageMachineHTTP(t *testing.T, caFile string) *http.Client {
	t.Helper()
	raw, err := crypto.ReadPrivateFile(caFile, 64<<10)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(raw))
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func m509UsageSeedTopology(t *testing.T, ctx context.Context, client *ent.Client, keys *crypto.Keyring, signer ed25519.PrivateKey, runID string, now time.Time) m509UsageBrowserFixture {
	t.Helper()
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	buyer := tx.User.Query().Where(user.UsernameEQ(m509UsageBuyer)).OnlyX(ctx)
	require.False(t, tx.Node.Query().Where(node.NameEQ(m509UsageL1Sampled)).ExistX(ctx), "seed only once per fresh browser run")
	area := tx.Area.Create().SetName("FAKE M509 usage area").SetEnabled(true).SaveX(ctx)
	ingressA := tx.Node.Create().SetName(m509UsageL1Sampled).SetType(node.TypeL1).SetStatus(node.StatusENABLED).
		SetAreaID(area.ID).SetMainIP("198.51.100.191").SaveX(ctx)
	ingressB := tx.Node.Create().SetName(m509UsageL1Peer).SetType(node.TypeL1).SetStatus(node.StatusENABLED).
		SetAreaID(area.ID).SetMainIP("198.51.100.192").SaveX(ctx)
	upstream := tx.Node.Create().SetName(m509UsageL2).SetType(node.TypeL2).SetStatus(node.StatusENABLED).
		SetAreaID(area.ID).SetMainIP("198.51.100.193").SaveX(ctx)
	l2 := tx.L2Config.Create().SetAreaID(area.ID).SetName("FAKE M509 usage L2").
		SetMode(l2config.ModeGLOBAL).SetLoadMethod(l2config.LoadMethodROUND_ROBIN).SaveX(ctx)
	require.NoError(t, tx.L2Member.Create().SetL2ConfigID(l2.ID).SetNodeID(upstream.ID).Exec(ctx))
	line := tx.LineGroup.Create().SetName("FAKE M509 usage line").SetResolveLabel("m509-primary").SetAreaID(area.ID).SetL2ConfigID(l2.ID).SaveX(ctx)
	for _, n := range []*ent.Node{ingressA, ingressB} {
		require.NoError(t, tx.LineMember.Create().SetLineGroupID(line.ID).SetNodeID(n.ID).SetIPSnapshot(n.MainIP).SetDNSLine("DEFAULT").Exec(ctx))
	}
	// The isolated sold rows need real FK bindings. The fake DNS account
	// stays disabled and no DNS task or provider request is created.
	dns := tx.DNSAccount.Create().SetName("FAKE M509 usage DNS").SetProvider("cloudflare").
		SetCredentialsCiphertext("FAKE M509 isolated fixture").SetTTL(600).SetEnabled(false).SaveX(ctx)
	root := tx.RootDomain.Create().SetDNSAccountID(dns.ID).SetDomain("m509-usage.invalid").SetZoneID("TEST_ONLY_M509_USAGE").SaveX(ctx)
	group := tx.PackageGroup.Create().SetName("FAKE M509 usage group").SaveX(ctx)
	plan := tx.PackagePlan.Create().SetName("FAKE M509 usage plan").SetSaleScope(packageplan.SaleScopePUBLIC).SetEnabled(true).
		SetGroupID(group.ID).SetAreaID(area.ID).SetLineGroupID(line.ID).SetRootDomainID(root.ID).SetL2(true).SetTrafficQuotaBytes(1 << 30).SaveX(ctx)
	snapshot, err := protojson.Marshal(&pb.UserPackageSnapshot{TrafficQuotaBytes: plan.TrafficQuotaBytes, L2: plan.L2})
	require.NoError(t, err)
	start, end := now.Add(-time.Hour), now.Add(24*time.Hour)
	open := func(name, label string) *ent.UserPackage {
		return tx.UserPackage.Create().SetUserID(uint64(buyer.ID)).SetPlanID(plan.ID).SetName(name).
			SetPlanSnapshotJSON(snapshot).SetLineGroupID(line.ID).SetRootDomainID(root.ID).SetRootDomain(root.Domain).SetDNSAccountID(dns.ID).
			SetCnameLabel(label).SetCnameFqdn(label + "." + root.Domain).SetLineFqdn(line.ResolveLabel + "." + root.Domain).
			SetStartedAt(start).SetExpiresAt(end).SetCnameDeleteAfter(end.Add(biz.PackageCNAMEGrace)).
			SetCurrentMonthStart(biz.PackageMonthStart(now, time.UTC)).SaveX(ctx)
	}
	zero, partial := open(m509UsageZero, "m509usage001"), open(m509UsagePartial, "m509usage002")
	placement := m509UsagePlacement{ingress: []*ent.Node{ingressA, ingressB}, upstream: upstream, l2: l2, packages: []*ent.UserPackage{zero, partial}}
	placement.publish(t, ctx, tx, keys, signer, now)
	require.NoError(t, tx.Commit())
	return m509UsageBrowserFixture{
		RunID: runID, Buyer: m509UsageBuyer, Outsider: m509UsageOutsider,
		PartialNode:    m509UsageBrowserNode{IP: ingressA.MainIP, Name: ingressA.Name},
		L2Node:         m509UsageBrowserNode{IP: upstream.MainIP, Name: upstream.Name},
		ZeroPackage:    m509UsageBrowserPackage{ID: strconv.FormatUint(zero.ID, 10), Name: zero.Name},
		PartialPackage: m509UsageBrowserPackage{ID: strconv.FormatUint(partial.ID, 10), Name: partial.Name},
	}
}

func m509UsageWriteHistory(t *testing.T, ctx context.Context, client *ent.Client, index *esx.Client, fixture m509UsageBrowserFixture, now time.Time) []m509UsageHistoryPoint {
	t.Helper()
	buyer := client.User.Query().Where(user.UsernameEQ(m509UsageBuyer)).OnlyX(ctx)
	outsider := client.User.Query().Where(user.UsernameEQ(m509UsageOutsider)).OnlyX(ctx)
	write := func(name, nodeName, packageID string, owner uint32, minute time.Time, revision int64, actual, billed uint64) {
		t.Helper()
		n := client.Node.Query().Where(node.NameEQ(nodeName)).OnlyX(ctx)
		digest := sha256.Sum256([]byte("TEST_ONLY_M509_BROWSER_" + fixture.RunID + "_" + name))
		body, err := json.Marshal(map[string]any{
			"@timestamp": minute.Format(time.RFC3339), "node_id": strconv.FormatUint(n.ID, 10), "resource_type": "site",
			"resource_id": packageID, "user_id": strconv.FormatUint(uint64(owner), 10), "user_package_id": packageID,
			"bytes_out": actual, "body_bytes_out": billed,
		})
		require.NoError(t, err)
		require.NoError(t, index.Write(ctx, "cdn-stat-minute", hex.EncodeToString(digest[:]), revision, body))
	}
	newer := now.Truncate(time.Minute).Add(-9 * time.Minute)
	older := newer.Add(-time.Minute)
	full := fixture.ZeroPackage.ID
	write("ingress", m509UsageL1Sampled, full, buyer.ID, newer, 1, 600, 300)
	write("ingress", m509UsageL1Sampled, full, buyer.ID, newer, 2, 1200, 300)
	write("internal", m509UsageL2, full, buyer.ID, older, 1, 0, 0)
	write("other-owner", m509UsageL1Peer, full, outsider.ID, newer, 1, 8000, 7000)
	write("other-package", m509UsageL1Peer, fixture.PartialPackage.ID, buyer.ID, newer, 1, 9000, 8000)
	return []m509UsageHistoryPoint{
		{StartAt: newer, BytesOut: "1200", BodyBytesOut: "300"},
		{StartAt: older, BytesOut: "0", BodyBytesOut: "0"},
	}
}
