//go:build integration && agent_integration

package server

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeconfigversion"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/internal/testtls"
	"cdn-go/pkg/configbundle"
	appcrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/l2policy"
	idemHeader "cdn-go/pkg/middleware/idempotency"
	"cdn-go/pkg/migrate"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/trans"
)

const (
	m512Zone       = "example.test"
	m512OriginBody = "TEST ONLY M512 origin\n"
	m512ProbePath  = "/m512-continuity"
)

// Keep machine request authentication on real time. Only the domain store
// and task lifecycle advance past the proven cache deadline.
type m512SwitchClock struct {
	frozen atomic.Pointer[time.Time]
	offset atomic.Int64
}

func (c *m512SwitchClock) now() time.Time {
	if at := c.frozen.Load(); at != nil {
		return *at
	}
	return time.Now().UTC().Add(time.Duration(c.offset.Load())).Truncate(time.Microsecond)
}

func (c *m512SwitchClock) freeze(at time.Time) {
	c.frozen.Store(&at)
}

func (c *m512SwitchClock) resumeAt(at time.Time) {
	c.offset.Store(int64(time.Until(at)))
	c.frozen.Store(nil)
}

func m512SwitchDatabase(t *testing.T, ctx context.Context, docker *m302Docker, clock *m512SwitchClock) (*ent.Client, *machineFixture) {
	t.Helper()
	pg := docker.create(nil, "--pull=never", "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data:rw,size=256m",
		"-e", "POSTGRES_USER=test_only_m512", "-e", "POSTGRES_DB=test_only_m512", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M512-database-password",
		"postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24")
	docker.command("start", pg)
	pgAddress := m512LoopbackAddress(t, docker.command("port", pg, "5432/tcp"))
	dsn := "postgres://test_only_m512:TEST-ONLY-M512-database-password@" + pgAddress + "/test_only_m512?sslmode=disable"
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 100*time.Millisecond)

	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	driver := entsql.OpenDB(dialect.Postgres, db)
	client := ent.NewClient(ent.Driver(driver))

	redisID := docker.create(nil, "--pull=never", "-p", "127.0.0.1::6379",
		"redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", "redis-server", "--save", "", "--appendonly", "no")
	docker.command("start", redisID)
	redisAddress := m512LoopbackAddress(t, docker.command("port", redisID, "6379/tcp"))
	cache := redis.NewClient(&redis.Options{Addr: redisAddress, MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.Eventually(t, func() bool { return cache.Ping(ctx).Err() == nil }, 10*time.Second, 100*time.Millisecond)
	machine := newMachineFixture(t, crud.NewEntClient[*ent.Client](client, driver), "postgres", cache)
	machine.agents.Store.Now = clock.now
	machine.tasks.System.Now = clock.now
	return client, machine
}

func m512LoopbackAddress(t *testing.T, address string) string {
	t.Helper()
	host, port, err := net.SplitHostPort(address)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", host)
	require.NotEmpty(t, port)
	return address
}

type m512SwitchNative struct {
	repo     *data.DNSRepo
	lines    *data.LineGroupRepo
	provider dnsprovider.Provider
	zone     dnsprovider.Zone
}

type m512NativeTransport struct {
	target    string
	transport *http.Transport
}

func (s m512NativeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "api.cloudflare.com" {
		return nil, errors.New("unexpected native DNS endpoint")
	}
	local := req.Clone(req.Context())
	local.URL.Scheme = "http"
	local.URL.Host = s.target
	local.Host = s.target
	return s.transport.RoundTrip(local)
}

func m512NativeDNS(t *testing.T, ctx context.Context, repo string, f *machineFixture) m512SwitchNative {
	t.Helper()
	// Reuse the M4-02 protocol handler with a test-owned temporary state file
	// and an ephemeral loopback port. The subprocess exits when stdin closes.
	statePath := filepath.Join(t.TempDir(), "native-dns.json")
	require.NoError(t, os.WriteFile(statePath, []byte(`{"records":{},"creates":0,"updates":0,"deletes":0}`), 0600))
	command := exec.CommandContext(ctx, "python3", "-B", "-c", `
import sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
from m402_dns_stub import start
server = start(Path(sys.argv[2]), 0)
print(server.server_port, flush=True)
sys.stdin.read()
server.shutdown()
server.server_close()
`, filepath.Join(repo, "scripts/tests"), statePath)
	in, err := command.StdinPipe()
	require.NoError(t, err)
	out, err := command.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, command.Start())
	t.Cleanup(func() {
		_ = in.Close()
		_ = command.Wait()
	})
	port, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err, "read native fixture loopback port")
	port = strings.TrimSpace(port)
	n, err := strconv.Atoi(port)
	require.NoError(t, err)
	require.Greater(t, n, 0)
	require.LessOrEqual(t, n, 65535)

	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	local := &http.Client{
		Timeout:   2 * time.Second,
		Transport: m512NativeTransport{target: net.JoinHostPort("127.0.0.1", port), transport: transport},
	}
	dns := data.NewDNSRepo(f.agents.Store, f.tasks.System, f.agents.Secrets)
	build := func(conf dnsprovider.Config) (dnsprovider.Provider, error) {
		if conf.Provider != "cloudflare" || !strings.HasPrefix(conf.Credentials["api_token"], "FAKE_M402_M512_") {
			return nil, errors.New("only the synthetic native DNS account is allowed")
		}
		conf.HTTPClient = local
		return dnsprovider.New(conf)
	}
	dns.BuildProvider = build
	lines := data.NewLineGroupRepo(dns)
	lines.References = data.NewPackageLineReferences(dns)
	dns.References = append(dns.References, lines)
	dns.LineGuard = lines.GuardTask
	dns.PackageDNS = data.NewUserPackageRepo(dns, lines)
	native, err := build(m512DNSCredentials().Config("cloudflare"))
	require.NoError(t, err)
	zone, err := native.FindZone(ctx, m512Zone)
	require.NoError(t, err)
	return m512SwitchNative{repo: dns, lines: lines, provider: native, zone: zone}
}

func m512DNSCredentials() biz.DNSCredentials {
	return biz.DNSCredentials{Credentials: map[string]string{"api_token": "FAKE_M402_M512_PROTOCOL_ONLY"}}
}

func (f m512SwitchNative) list(ctx context.Context, name, kind string) ([]dnsprovider.Record, error) {
	return f.provider.ListRecords(ctx, f.zone, dnsprovider.RecordFilter{Name: name, Type: kind})
}

func m512SwitchMaster(t *testing.T, f *machineFixture) (*data.NodeConfigRepo, string, string, string) {
	t.Helper()
	public, signer, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := data.NewNodeConfigRepo(f.agents.Store, f.tasks.System, signer)
	f.agents.Versions = configs
	f.service.Configurations = configs
	f.service.Registration.ConfigSigningPublicKey = public
	handler, _, err := communicationRoutes(f.service, false)
	require.NoError(t, err)
	dir := t.TempDir()
	material, err := testtls.Write(dir, "host.docker.internal", "localhost")
	require.NoError(t, err)
	pair, err := tls.LoadX509KeyPair(material.CertFile, material.KeyFile)
	require.NoError(t, err)
	server := httptest.NewUnstartedServer(handler)
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	require.NoError(t, err)
	require.NoError(t, server.Listener.Close())
	server.Listener = listener
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	server.StartTLS()
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	ca, err := os.ReadFile(material.CAFile)
	require.NoError(t, err)
	block, _ := pem.Decode(ca)
	require.NotNil(t, block)
	pin := sha256.Sum256(block.Bytes)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	return configs, port, material.CAFile, hex.EncodeToString(pin[:])
}

type m512SwitchAgent struct {
	id          uint64
	ip          string
	httpAddress string
	accessLog   string
}

func m512StartSwitchAgents(t *testing.T, ctx context.Context, repo string, docker *m302Docker, f *machineFixture, client *ent.Client, masterPort, caPath, caPin string) (m512SwitchAgent, m512SwitchAgent, string) {
	t.Helper()
	work := t.TempDir()
	binary := filepath.Join(work, "cdn-agent")
	build := exec.CommandContext(ctx, "go", "-C", filepath.Join(repo, "agent"), "build", "-tags=production",
		"-trimpath", "-ldflags=-X main.version=0.0.0-test-only-m512", "-o", binary, "./cmd/cdn-agent")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64", "GOPROXY=off")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "build the cached production Agent: %s", output)
	check := exec.CommandContext(ctx, "python3", filepath.Join(repo, "edge/build/runtime.py"), "--cached-only")
	output, err = check.CombinedOutput()
	require.NoError(t, err, "verify cached OpenResty runtime: %s", output)
	var lock struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	raw, err := os.ReadFile(filepath.Join(repo, "edge/images.lock.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &lock))
	var image string
	for _, v := range lock.RuntimeMatrix {
		if v.Name == "ubuntu:24.04" {
			image = v.Image
		}
	}
	require.NotEmpty(t, image)
	version, err := os.ReadFile(filepath.Join(repo, "edge/VERSION"))
	require.NoError(t, err)
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-"+strings.TrimSpace(string(version))+"-linux-amd64.tar.gz")
	require.FileExists(t, archive)
	ca, err := os.ReadFile(caPath)
	require.NoError(t, err)
	tokens := &biz.InstallTokenUsecase{
		Repository: data.NewInstallTokenRepo(f.agents.Store), Catalog: f.agents.Catalog,
		License: f.agents.Store.License, TTL: time.Hour, Now: f.agents.Store.Now,
	}

	var agents [2]m512SwitchAgent
	var gateway string
	for i, ip := range []string{"192.0.2.121", "192.0.2.122"} {
		dir := filepath.Join(work, "node-"+strconv.Itoa(i))
		require.NoError(t, os.Mkdir(dir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ca.pem"), ca, 0600))
		conf, err := json.Marshal(map[string]string{
			"master_url": "https://host.docker.internal:" + masterPort,
			"ca_file":    "/fixture/ca.pem", "ca_sha256": caPin, "main_ip": ip,
			"root": "/fixture/agent", "edge_root": "/fixture/edge",
			"openresty_binary": "/runtime/cdn-openresty/bin/openresty",
		})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "agent.yaml"), conf, 0600))
		issued, err := tokens.Issue(ctx, 1, &pb.IssueInstallTokenRequest{AreaId: f.area, ReleaseVersion: testnodeartifacts.Version})
		require.NoError(t, err)
		id := docker.create([]string{"CDN_AGENT_INSTALL_TOKEN=" + issued.Token}, "--pull=never", "--platform", "linux/amd64",
			"-p", "127.0.0.1::80", "--add-host", "host.docker.internal:host-gateway",
			"-v", dir+":/fixture", "-v", binary+":/cdn-agent:ro", "-v", archive+":/runtime.tar.gz:ro",
			"-e", "CDN_AGENT_INSTALL_TOKEN", image, "sh", "-c",
			"mkdir /runtime && tar -xzf /runtime.tar.gz -C /runtime && exec /cdn-agent --config /fixture/agent.yaml")
		docker.command("start", id)
		require.Eventually(t, func() bool {
			count, err := client.Node.Query().Where(node.MainIPEQ(ip)).Count(ctx)
			return err == nil && count == 1
		}, 25*time.Second, 100*time.Millisecond, "real Agent registration")
		n := client.Node.Query().Where(node.MainIPEQ(ip)).OnlyX(ctx)
		// The M3-07 provisioning flow is independent of package switching.
		require.NoError(t, client.Node.UpdateOneID(n.ID).SetType(node.TypeL1).SetStatus(node.StatusENABLED).Exec(ctx))
		agents[i] = m512SwitchAgent{
			id: n.ID, ip: ip, httpAddress: m512LoopbackAddress(t, docker.command("port", id, "80/tcp")),
			accessLog: filepath.Join(dir, "log-output", "access.json"),
		}
		addresses := strings.Fields(docker.command("exec", id, "getent", "ahostsv4", "host.docker.internal"))
		require.NotEmpty(t, addresses)
		resolved, err := netip.ParseAddr(addresses[0])
		require.NoError(t, err)
		require.True(t, resolved.Is4() && resolved.IsPrivate(), "fixture origin must be on the local Docker gateway")
		if i == 0 {
			gateway = resolved.String()
		} else {
			require.Equal(t, gateway, resolved.String())
		}
	}
	return agents[0], agents[1], gateway
}

func m512SwitchOrigin(t *testing.T) int {
	t.Helper()
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != m512ProbePath || !strings.HasSuffix(r.Host, "."+m512Zone) {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, m512OriginBody)
	}))
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	require.NoError(t, err)
	require.NoError(t, origin.Listener.Close())
	origin.Listener = listener
	origin.Start()
	t.Cleanup(origin.Close)
	return listener.Addr().(*net.TCPAddr).Port
}

func m512SwitchCatalog(t *testing.T, ctx context.Context, client *ent.Client, f *machineFixture, native m512SwitchNative, old, next m512SwitchAgent) (*data.PackagePurchaseRepo, *pb.AdminPackagePurchaseResult, uint64, data.PackageChangeActor) {
	t.Helper()
	credentials, err := json.Marshal(m512DNSCredentials())
	require.NoError(t, err)
	account, err := native.repo.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{
		Name: trans.Ptr("TEST ONLY M512 DNS"), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(string(credentials)),
		Ttl: trans.Ptr(uint32(m512OldTTL / time.Second)),
	}})
	clear(credentials)
	require.NoError(t, err)
	root, err := native.repo.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr(m512Zone), DnsAccountId: &account.Id}})
	require.NoError(t, err)
	catalog := data.NewPackageRepo(native.lines)
	group, err := catalog.CreateGroup(ctx, &pb.CreatePackageGroupRequest{Data: &pb.PackageGroup{Name: trans.Ptr("TEST ONLY M512 catalog")}})
	require.NoError(t, err)
	var planIDs [2]uint64
	for i, agent := range []m512SwitchAgent{old, next} {
		name := "TEST ONLY M512 line " + strconv.Itoa(i)
		line, err := native.lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{Name: &name, AreaId: &f.area}})
		require.NoError(t, err)
		_, err = native.lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{
			Id: line.Id, Revision: line.Revision, Members: []*pb.LineMemberInput{{NodeId: agent.id, DnsLine: "DEFAULT"}},
		})
		require.NoError(t, err)
		plan, err := catalog.CreatePlan(ctx, &pb.CreatePackagePlanRequest{Data: &pb.PackagePlan{
			Name: &name, GroupId: &group.Id, AreaId: &f.area, RootDomainId: &root.Id, LineGroupId: &line.Id,
			Enabled: trans.Ptr(true), SaleScope: trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC),
			TrafficQuotaBytes: trans.Ptr(int64(1 << 30)), PriceMonth: trans.Ptr("0"),
			WebsiteLimit: trans.Ptr(uint32(1)), DomainLimit: trans.Ptr(uint32(1)), RootDomainLimit: trans.Ptr(uint32(1)),
		}})
		require.NoError(t, err)
		planIDs[i] = plan.Id
	}
	admin := client.User.Create().SetTenantID(0).SetStatus(user.StatusNormal).SetUsername("test_only_m512_admin").SetUserType(appjwt.UserTypeAdmin).SaveX(ctx)
	owner := client.User.Create().SetTenantID(0).SetStatus(user.StatusNormal).SetUsername("test_only_m512_owner").SetUserType(appjwt.UserTypeCustomer).SaveX(ctx)
	customers := client.UserGroup.Create().SetName("TEST ONLY M512 customers").SaveX(ctx)
	require.NoError(t, client.CustomerProfile.Create().SetUserID(uint64(owner.ID)).SetUserGroupID(customers.ID).Exec(ctx))
	keys, ok := f.agents.Secrets.(*appcrypto.Keyring)
	require.True(t, ok)
	finance, err := data.NewFinanceRepo(client, f.agents.Store.License)
	require.NoError(t, err)
	purchase := data.NewPackagePurchaseRepo(f.agents.Store, native.repo.PackageDNS, finance,
		data.NewMarketingRepo(f.agents.Store), data.NewPackageEntitlementsRepo(f.agents.Store), keys)
	assigned := m512WithIdempotency(t, ctx, "TEST-ONLY-M512-assign", func(ctx context.Context) (*pb.AdminPackagePurchaseResult, error) {
		return purchase.Assign(ctx, admin.ID, &pb.AdminAssignPackageRequest{
			UserId: uint64(owner.ID), PlanId: planIDs[0], Name: "TEST ONLY M512 sold package",
			Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		})
	})
	return purchase, assigned, planIDs[1], data.PackageChangeActor{OperatorID: admin.ID}
}

func m512WithIdempotency[T any](t *testing.T, ctx context.Context, key string, work func(context.Context) (T, error)) T {
	t.Helper()
	var result T
	var workErr error
	server := kratosHTTP.NewServer(kratosHTTP.Middleware(idemHeader.Server()))
	server.Route("/").POST("/test", func(h kratosHTTP.Context) error {
		_, err := h.Middleware(func(ctx context.Context, _ any) (any, error) {
			result, workErr = work(ctx)
			return nil, workErr
		})(h, nil)
		return err
	})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", nil)
	req.Header.Set(idemHeader.Header, key)
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)
	if workErr != nil {
		t.Fatalf("package mutation failed: %s", kerrors.Reason(workErr))
	}
	require.Less(t, w.Code, http.StatusBadRequest, "the mutation passed the idempotency middleware")
	return result
}

// Only this synthetic website stands in for M6 resource storage. Placement,
// disable reasons and withdrawal are produced by the real package projection.
type m512SwitchSite struct {
	packages         *data.UserPackageRepo
	now              func() time.Time
	packageID, owner uint64
	host, originIP   string
	originPort       int
}

func (s m512SwitchSite) Snapshot(ctx context.Context, client *ent.Client, bundle *configbundle.Bundle) ([]string, error) {
	bundle.Nginx["log_dir"] = json.RawMessage(`"/fixture/log-output"`)
	nodeID, err := strconv.ParseUint(bundle.Node.ID, 10, 64)
	if err != nil {
		return nil, err
	}
	site := configbundle.HTTPSitePolicy{
		SitePolicy: configbundle.SitePolicy{
			ID: "1", UserID: strconv.FormatUint(s.owner, 10), UserPackageID: strconv.FormatUint(s.packageID, 10),
			Hosts: []string{s.host}, HTTPPorts: []int{80}, HTTPSPorts: []int{},
			DisableReasons: []string{}, LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4},
		},
		Origin: configbundle.OriginPolicy{Address: s.originIP, Protocol: "HTTP", HTTPPort: s.originPort, HTTPSPort: s.originPort, HostMode: "REQUEST_HOST"},
		Cache:  configbundle.CachePolicy{Rules: []configbundle.CacheRule{}},
	}
	placed, err := s.packages.ProjectPackageHTTPSite(ctx, client, nodeID, &site, s.now())
	if err != nil || !placed {
		return nil, err
	}
	raw, err := json.Marshal(site)
	if err != nil {
		return nil, err
	}
	bundle.SchemaVersion = configbundle.L2SchemaVersion
	bundle.Node.L2Policy = &configbundle.L2NodePolicy{
		Context: l2policy.Context{AreaID: bundle.Node.AreaID, Labels: []string{}}, TrustedL1: []configbundle.L1Peer{},
	}
	bundle.Sites = append(bundle.Sites, raw)
	return nil, nil
}

func (s m512SwitchSite) ReferenceTables() []string { return nil }

func (s m512SwitchSite) Usage(_ context.Context, _ *ent.Client, owner, packageID uint64) (biz.PackageChangeResourceUsage, error) {
	if owner != s.owner || packageID != s.packageID {
		return biz.PackageChangeResourceUsage{}, errors.New("unexpected synthetic website owner or package")
	}
	return biz.PackageChangeResourceUsage{Websites: 1, Domains: 1, RootDomains: 1}, nil
}

type m512SwitchWorker struct {
	machine *machineFixture
	configs *data.NodeConfigRepo
	dns     *data.DNSRepo
	now     func() time.Time
}

func (w m512SwitchWorker) step(t *testing.T, ctx context.Context, kinds ...string) (bool, string) {
	t.Helper()
	system := w.machine.tasks.System
	job, err := system.ClaimTask(ctx, w.now(), kinds)
	require.NoError(t, err)
	if job == nil {
		return false, ""
	}
	var outcome error
	switch job.Kind {
	case biz.ConfigBuildTask:
		raw, err := system.LoadTaskPayload(ctx, job)
		require.NoError(t, err)
		var input biz.ConfigBuildInput
		err = json.Unmarshal(raw, &input)
		clear(raw)
		require.NoError(t, err)
		outcome = (biz.ConfigBuild{Repository: w.configs, Wakeup: w.machine.tasks.Wakeup}).Execute(ctx, job, input)
	case biz.PackageDNSJob:
		outcome = w.dns.PackageDNS.ExecuteDNS(ctx, job)
	case biz.DNSRecordTaskType:
		outcome = w.dns.Execute(ctx, job)
	case biz.PackageSwitchJob:
		outcome = w.dns.PackageDNS.ExecutePackageSwitch(ctx, job)
	default:
		t.Fatalf("unexpected fixture task kind %s", job.Kind)
	}
	var deferred *biz.TaskDeferred
	var cancelled *biz.TaskCancellation
	reason, cancelReason := "", ""
	switch {
	case errors.As(outcome, &deferred):
		reason = deferred.Reason
	case errors.As(outcome, &cancelled):
		cancelReason = cancelled.Reason
	}
	require.NoError(t, system.FinishTask(ctx, job, w.now(), outcome, cancelReason))
	if outcome != nil && reason == "" && cancelReason == "" {
		t.Fatalf("%s task failed: %s", job.Kind, kerrors.Reason(outcome))
	}
	return true, reason
}

func (w m512SwitchWorker) until(t *testing.T, ctx context.Context, description string, ready func() bool, kinds ...string) {
	t.Helper()
	wait := time.NewTimer(35 * time.Second)
	defer wait.Stop()
	tick := time.NewTicker(75 * time.Millisecond)
	defer tick.Stop()
	for {
		if ready() {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("timed out awaiting %s", description)
		}
		for _, kind := range kinds {
			if kind == biz.ConfigBuildTask {
				require.NoError(t, w.configs.Merge(ctx))
				break
			}
		}
		w.step(t, ctx, kinds...)
		select {
		case <-ctx.Done():
			t.Fatalf("timed out awaiting %s", description)
		case <-wait.C:
			t.Fatalf("timed out awaiting %s", description)
		case <-tick.C:
		}
	}
}

func (w m512SwitchWorker) awaitApplied(t *testing.T, ctx context.Context, client *ent.Client, nodeID, prior uint64) uint64 {
	t.Helper()
	var version uint64
	w.until(t, ctx, fmt.Sprintf("Agent %d APPLIED after version %d", nodeID, prior), func() bool {
		publication, err := w.configs.GetPublication(ctx, nodeID)
		require.NoError(t, err)
		version = publication.GetAppliedVersion()
		return publication.GetStatus() == "SYNCED" && publication.GetOnline() && version > prior &&
			version == publication.GetDesiredVersion() && publication.GetBuiltGeneration() >= publication.GetRequestedGeneration()
	}, biz.ConfigBuildTask)
	receipt := client.NodeConfigVersion.Query().Where(nodeconfigversion.NodeIDEQ(nodeID), nodeconfigversion.VersionEQ(version)).OnlyX(ctx)
	require.Equal(t, nodeconfigversion.StatusSYNCED, receipt.Status)
	require.True(t, receipt.ResultHash != "" && receipt.ResultCiphertext != "", "persisted authenticated config result")
	return version
}

type m512SwitchTraffic struct {
	native    m512SwitchNative
	host      string
	endpoints map[string]m512SwitchAgent
	http      *http.Client
}

func newM512SwitchTraffic(t *testing.T, native m512SwitchNative, host string, agents ...m512SwitchAgent) m512SwitchTraffic {
	t.Helper()
	transport := &http.Transport{DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	f := m512SwitchTraffic{
		native: native, host: host, endpoints: map[string]m512SwitchAgent{},
		http: &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	for _, agent := range agents {
		f.endpoints[agent.ip] = agent
	}
	return f
}

func (f m512SwitchTraffic) request(ctx context.Context, agent m512SwitchAgent, status int, version uint64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+agent.httpAddress+m512ProbePath, nil)
	if err != nil {
		return err
	}
	req.Host = f.host
	resp, err := f.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return err
	}
	if resp.StatusCode != status {
		return fmt.Errorf("edge %s returned status %d, want %d", agent.ip, resp.StatusCode, status)
	}
	if status == http.StatusOK && string(body) != m512OriginBody {
		return fmt.Errorf("edge %s returned the wrong origin response", agent.ip)
	}
	if status == http.StatusNotFound {
		reported, err := strconv.ParseUint(resp.Header.Get("X-CDN-Config-Version"), 10, 64)
		if err != nil || reported != version {
			return fmt.Errorf("edge %s reported configuration version %d, expected %d", agent.ip, reported, version)
		}
	}
	return nil
}

func (f m512SwitchTraffic) expect(t *testing.T, ctx context.Context, agent m512SwitchAgent, status int, version uint64) {
	t.Helper()
	require.NoError(t, f.request(ctx, agent, status, version))
	if status == http.StatusOK && version != 0 {
		require.Eventually(t, func() bool {
			file, err := os.Open(agent.accessLog)
			if err != nil {
				return false
			}
			defer file.Close()
			lines := bufio.NewScanner(file)
			for lines.Scan() {
				var record struct {
					Host    string `json:"host"`
					Path    string `json:"uri_path"`
					Status  int    `json:"status"`
					Version string `json:"config_version"`
				}
				if json.Unmarshal(lines.Bytes(), &record) == nil && record.Host == f.host && record.Path == m512ProbePath &&
					record.Status == status && record.Version == strconv.FormatUint(version, 10) {
					return true
				}
			}
			return false
		}, 3*time.Second, 50*time.Millisecond, "OpenResty access log contains the applied configuration version")
	}
}

func (f m512SwitchTraffic) resolve(ctx context.Context) (m512SwitchAgent, error) {
	aliases, err := f.native.list(ctx, f.host, "CNAME")
	if err != nil {
		return m512SwitchAgent{}, err
	}
	if len(aliases) != 1 || len(aliases[0].Values) != 1 {
		return m512SwitchAgent{}, errors.New("expected one native package CNAME")
	}
	answers, err := f.native.list(ctx, aliases[0].Values[0], "A")
	if err != nil {
		return m512SwitchAgent{}, err
	}
	if len(answers) != 1 || len(answers[0].Values) != 1 {
		return m512SwitchAgent{}, errors.New("expected one native A value")
	}
	agent, known := f.endpoints[answers[0].Values[0]]
	if !known {
		return m512SwitchAgent{}, errors.New("native A pointed outside the test-owned agents")
	}
	return agent, nil
}

type m512SwitchProbe struct {
	cancel context.CancelFunc
	done   chan struct{}
	counts map[string]int
	err    error
}

func (f m512SwitchTraffic) start(t *testing.T, parent context.Context) *m512SwitchProbe {
	t.Helper()
	ctx, cancel := context.WithCancel(parent)
	probe := &m512SwitchProbe{cancel: cancel, done: make(chan struct{}), counts: map[string]int{}}
	t.Cleanup(func() { cancel(); <-probe.done })
	go func() {
		defer close(probe.done)
		tick := time.NewTicker(75 * time.Millisecond)
		defer tick.Stop()
		for {
			agent, err := f.resolve(ctx)
			if err == nil {
				err = f.request(ctx, agent, http.StatusOK, 0)
			}
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				probe.err = err
				return
			}
			probe.counts[agent.ip]++
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return probe
}

func (p *m512SwitchProbe) assertContinuity(t *testing.T, oldIP, newIP string) {
	t.Helper()
	p.cancel()
	<-p.done
	require.NoError(t, p.err, "same-Host traffic interrupted")
	require.Positive(t, p.counts[oldIP], "continuous client reached old Agent")
	require.Positive(t, p.counts[newIP], "continuous client reached new Agent")
	t.Logf("same-Host successful requests through native readback: old=%d new=%d", p.counts[oldIP], p.counts[newIP])
}
