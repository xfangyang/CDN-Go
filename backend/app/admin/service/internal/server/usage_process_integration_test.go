//go:build integration && agent_integration && m306_review

package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	cdnpb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/internal/testtls"
	"cdn-go/pkg/agentproto"
	appcrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/migrate"
	"cdn-go/pkg/usageproto"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	crud "github.com/tx7do/go-crud/entgo"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/proto"
)

type m306Dependencies struct {
	DSN          string `json:"dsn"`
	RedisAddress string `json:"redis_address"`
	Database     string `json:"database"`
}
type m306ES struct {
	URL, Username, Project string
	CAFile                 string `json:"ca_file"`
	MasterPassword         string `json:"master_password"`
}
type m306Ownership struct{}

func (m306Ownership) Owner(_ context.Context, _ *ent.Client, node uint64, kind string, id uint64, _ time.Time) (uint64, uint64, bool, error) {
	if node == 1 && ((kind == "site" && id >= 1 && id <= 4) || (kind == "stream" && id >= 10 && id <= 12)) {
		owner := uint64(1)
		if kind == "site" && id == 2 {
			owner = 2
		}
		return owner, owner, true, nil
	}
	if node == 2 && kind == "site" && id == 99 {
		return 2, 2, true, nil
	}
	return 0, 0, false, nil
}
func m306Read(t *testing.T, path string, out any) {
	t.Helper()
	raw, e := os.ReadFile(path)
	require.NoError(t, e)
	require.NoError(t, json.Unmarshal(raw, out))
}
func m306Write(t *testing.T, path string, value any) {
	t.Helper()
	raw, e := json.MarshalIndent(value, "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(path, raw, 0600))
}
func m306ESClient(t *testing.T, private m306ES) *esx.Client {
	t.Helper()
	c, e := esx.New(esx.Config{URL: private.URL, CAFile: private.CAFile, Username: private.Username, Password: private.MasterPassword})
	require.NoError(t, e)
	t.Cleanup(c.Close)
	return c
}

// M3-06: producer is an independent Linux process using the actual Agent client,
// spool and native Lua. No fake HTTP persistence or production demo resources.
func TestM306RealMinuteIngestionAndESRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	depFile := os.Getenv("CDN_M306_DEPENDENCIES")
	require.NotEmpty(t, depFile, "explicit isolated review dependencies required")
	work := filepath.Dir(depFile)
	_, e := os.Stat(filepath.Join(work, "SUCCESS"))
	require.True(t, os.IsNotExist(e), "retained final dataset must use the reuse case")
	var deps m306Dependencies
	m306Read(t, depFile, &deps)
	require.Equal(t, "cdn_go_m306", deps.Database)
	var private m306ES
	m306Read(t, filepath.Join(work, "es/private.json"), &private)
	db, e := sql.Open("pgx", deps.DSN)
	require.NoError(t, e)
	driver := entsql.OpenDB(dialect.Postgres, db)
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	require.Zero(t, client.Node.Query().CountX(ctx), "fresh candidate required; never reseed a passed dataset")
	cache := redis.NewClient(&redis.Options{Addr: deps.RedisAddress, DB: 6, MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.NoError(t, cache.Ping(ctx).Err())
	master := filepath.Join(work, "master")
	require.NoError(t, os.MkdirAll(master, 0700))
	f := newMachineFixture(t, crud.NewEntClient[*ent.Client](client, driver), "postgres", cache, filepath.Join(master, "artifacts"))
	esClient := m306ESClient(t, private)
	metrics := &data.NodeMetricRepo{System: f.tasks.System, Writer: esClient}
	usage := &data.UsageRepo{Agents: f.agents, Telemetry: metrics, Sources: []data.UsageOwnershipSource{m306Ownership{}}}
	f.agents.Metrics = metrics
	f.service.UsageReports = &biz.Usage{Repository: usage, Now: f.agents.Store.Now}
	configKey := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x54}, 32))
	f.service.Registration.ConfigSigningPublicKey = configKey.Public().(ed25519.PublicKey)
	m306Write(t, filepath.Join(master, "fixture.json"), map[string]any{"license_public": f.licensePublic, "catalog_public": f.catalogPublic, "area_id": f.area})
	handler, _, e := communicationRoutes(f.service, false)
	require.NoError(t, e)
	var lost atomic.Bool
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agent/v1/usage" && lost.CompareAndSwap(false, true) {
			result := httptest.NewRecorder()
			handler.ServeHTTP(result, r)
			if result.Code == http.StatusOK {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
				return
			}
			for k, v := range result.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(result.Code)
			_, _ = w.Write(result.Body.Bytes())
			return
		}
		handler.ServeHTTP(w, r)
	})
	runtimeDir := filepath.Join(work, "runtime")
	require.NoError(t, os.MkdirAll(runtimeDir, 0700))
	material, e := testtls.Write(filepath.Join(runtimeDir, "tls"), "host.docker.internal", "localhost")
	require.NoError(t, e)
	pair, e := tls.LoadX509KeyPair(material.CertFile, material.KeyFile)
	require.NoError(t, e)
	server := httptest.NewUnstartedServer(wrapped)
	listener, e := net.Listen("tcp", "0.0.0.0:0")
	require.NoError(t, e)
	require.NoError(t, server.Listener.Close())
	server.Listener = listener
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	server.StartTLS()
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	_, port, e := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, e)
	ca, e := os.ReadFile(material.CAFile)
	require.NoError(t, e)
	block, _ := pem.Decode(ca)
	require.NotNil(t, block)
	pin := sha256.Sum256(block.Bytes)
	m306Write(t, filepath.Join(runtimeDir, "auth.json"), map[string]any{"master_url": "https://host.docker.internal:" + port, "ca_file": "/fixture/tls/" + filepath.Base(material.CAFile), "ca_sha256": hex.EncodeToString(pin[:]), "install_token": f.token})
	repo := m302ProjectRoot(t)
	build := exec.CommandContext(ctx, "go", "-C", filepath.Join(repo, "agent"), "test", "-c", "-tags=integration,m306_review", "-o", filepath.Join(runtimeDir, "apply.test"), "./internal/apply")
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	raw, e := build.CombinedOutput()
	require.NoError(t, e, "Linux fixture build: %s", raw)
	require.NoError(t, os.Chmod(filepath.Join(runtimeDir, "apply.test"), 0700))
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-1.31.1.1-cdn.1-linux-amd64.tar.gz")
	var lock struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	m306Read(t, filepath.Join(repo, "edge/images.lock.json"), &lock)
	image := ""
	for _, item := range lock.RuntimeMatrix {
		if item.Name == "ubuntu:24.04" {
			image = item.Image
		}
	}
	require.NotEmpty(t, image)
	docker := newM302Docker(t)
	// The retained local ES container is stopped, so PG commit cannot rely on ES.
	esContainer := private.Project + "-es-1"
	require.Equal(t, "cdn-go-m306-es", private.Project)
	docker.command("stop", esContainer)
	t.Cleanup(func() { docker.command("start", esContainer) })
	container := docker.create(nil, "--platform", "linux/amd64", "--label", "cdn-go.m306=native", "--add-host", "host.docker.internal:host-gateway", "-v", runtimeDir+":/fixture", "-v", archive+":/package.tar.gz:ro", "-e", "CDN_M304_LINUX=1", image, "sh", "-c", "mkdir /runtime && tar -xzf /package.tar.gz -C /runtime && exec /fixture/apply.test -test.run '^TestM306RealUsageHandoff$' -test.v")
	docker.command("start", container)
	code := docker.command("wait", container)
	logs := docker.command("logs", container)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "dist/validation/M3-06/native-output.log"), []byte(logs), 0600))
	require.Equal(t, "0", code, "native fixture: %s", logs)
	require.True(t, lost.Load())
	var rows []usageproto.Row
	m306Read(t, filepath.Join(runtimeDir, "result/metering.json"), &rows)
	require.Len(t, rows, 5)
	require.Equal(t, 1, client.Node.Query().CountX(ctx))
	require.Equal(t, 1, client.NodeAgent.Query().CountX(ctx))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_usage_minute").Scan(&count))
	require.Equal(t, 5, count)
	// First real consumer attempt fails against the stopped ES, without undoing PG.
	clock := time.Now().UTC()
	f.tasks.System.Now = func() time.Time { return clock }
	job, e := f.tasks.System.ClaimTask(ctx, clock, []string{biz.TelemetryTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	deliveryErr := metrics.Execute(ctx, job)
	require.Error(t, deliveryErr)
	require.NoError(t, f.tasks.System.FinishTask(ctx, job, clock, deliveryErr, ""))
	state := client.Outbox.GetX(ctx, job.ID)
	require.Equal(t, outbox.StatusRETRY, state.Status)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_usage_minute").Scan(&count))
	require.Equal(t, 5, count)
	docker.command("start", esContainer)
	// Docker's random loopback mapping may change after stop/start; reconnect to
	// this same retained container rather than keeping a stale published port.
	private.URL = "https://" + docker.command("port", esContainer, "9200/tcp")
	var esState map[string]any
	m306Read(t, filepath.Join(work, "es/private.json"), &esState)
	esState["url"] = private.URL
	m306Write(t, filepath.Join(work, "es/private.json"), esState)
	esClient = m306ESClient(t, private)
	metrics.Writer = esClient
	require.Eventually(t, func() bool { return esClient.Ensure(ctx) == nil }, 45*time.Second, 200*time.Millisecond)
	clock = clock.Add(time.Minute + time.Second)
	drain := func() {
		t.Helper()
		for i := 0; i < 100; i++ {
			job, e := f.tasks.System.ClaimTask(ctx, clock, []string{biz.TelemetryTask})
			require.NoError(t, e)
			if job == nil {
				return
			}
			e = metrics.Execute(ctx, job)
			require.NoError(t, e)
			require.NoError(t, f.tasks.System.FinishTask(ctx, job, clock, nil, ""))
		}
		t.Fatal("telemetry queue failed to drain")
	}
	drain()
	checkES := func(expected int) {
		t.Helper()
		page, e := esClient.LatestPage(ctx, "cdn-stat-minute", "1", time.Now().Add(-2*time.Hour), time.Now().Add(time.Hour), "")
		require.NoError(t, e)
		require.Len(t, page.Documents, expected)
		actual := map[string]struct{ Requests, Body, Out uint64 }{}
		for _, raw := range page.Documents {
			var d struct {
				Type     string  `json:"resource_type"`
				ID       string  `json:"resource_id"`
				Requests uint64  `json:"requests"`
				Body     uint64  `json:"body_bytes_out"`
				Out      uint64  `json:"bytes_out"`
				BPS      float64 `json:"bandwidth_bps"`
			}
			require.NoError(t, json.Unmarshal(raw, &d))
			require.InDelta(t, float64(d.Out)*8/60, d.BPS, 0.000001)
			actual[d.Type+":"+d.ID] = struct{ Requests, Body, Out uint64 }{d.Requests, d.Body, d.Out}
		}
		for _, row := range rows {
			v, ok := actual[row.ResourceType+":"+row.ResourceID]
			require.True(t, ok)
			require.Equal(t, row.Requests, v.Requests)
			require.Equal(t, row.BodyBytesOut, v.Body)
			require.Equal(t, row.BytesOut, v.Out)
		}
	}
	checkES(5)
	// Exact/reordered/concurrent retries must not add totals or delivery tasks.
	posted := func(in []usageproto.Row, id uint64, credential []byte) int {
		req := usageproto.Request(in)
		body, e := agentproto.Encode(req)
		require.NoError(t, e)
		copyFixture := *f
		copyRequest := proto.Clone(f.request).(*agentpb.RegisterRequest)
		copyRequest.Credential = credential
		copyFixture.request = copyRequest
		return machineRequest(t, handler, &copyFixture, "POST", "/agent/v1/usage", body, id).Code
	}
	agent := client.NodeAgent.Query().OnlyX(ctx)
	credential, e := f.agents.Credential(ctx, agent.NodeID)
	require.NoError(t, e)
	defer clear(credential)
	tasksBefore := client.Outbox.Query().CountX(ctx)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			if posted(rows, 1, credential) != 200 {
				t.Error("concurrent exact retry rejected")
			}
		})
	}
	wg.Wait()
	require.Equal(t, tasksBefore, client.Outbox.Query().CountX(ctx))
	reversed := append([]usageproto.Row(nil), rows...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	require.Equal(t, 200, posted(reversed, 1, credential))
	before := count
	valid := rows[0]
	valid.ResourceType = "site"
	valid.ResourceID = "3"
	valid.CacheHits = 0
	valid.Status2xx = 0
	valid.Status3xx = 0
	valid.Status4xx = 0
	valid.Status5xx = 0
	invalid := valid
	invalid.ResourceID = "999"
	require.Equal(t, 400, posted([]usageproto.Row{valid, invalid}, 1, credential))
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_usage_minute").Scan(&count))
	require.Equal(t, before, count)
	// The production path with no real ownership source always denies synthetic rows.
	closed := &data.UsageRepo{Agents: f.agents, Telemetry: metrics}
	require.Error(t, closed.StoreUsage(ctx, 1, []usageproto.Row{valid}))
	_, e = db.ExecContext(ctx, `CREATE FUNCTION test_only_m306_fail_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'TEST_ONLY_M306_ENQUEUE_FAILURE'; END $$; CREATE TRIGGER test_only_m306_fail_outbox BEFORE INSERT ON cdn_outbox FOR EACH ROW EXECUTE FUNCTION test_only_m306_fail_outbox()`)
	require.NoError(t, e)
	code = strconv.Itoa(posted([]usageproto.Row{valid}, 1, credential))
	_, dropErr := db.ExecContext(ctx, `DROP TRIGGER test_only_m306_fail_outbox ON cdn_outbox; DROP FUNCTION test_only_m306_fail_outbox()`)
	require.NoError(t, dropErr)
	require.Equal(t, "500", code)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_usage_minute").Scan(&count))
	require.Equal(t, before, count)
	// A second authenticated node can report its own fixture, never node 1's sites.
	issue := &biz.InstallTokenUsecase{Repository: data.NewInstallTokenRepo(f.agents.Store), Catalog: f.agents.Catalog, License: f.agents.Store.License, TTL: 24 * time.Hour, Now: f.agents.Store.Now}
	issued, e := issue.Issue(ctx, 1, &cdnpb.IssueInstallTokenRequest{AreaId: f.area, ReleaseVersion: testnodeartifacts.Version})
	require.NoError(t, e)
	second := proto.Clone(f.request).(*agentpb.RegisterRequest)
	second.InstallToken = issued.Token
	second.InstallationId = uuid.NewString()
	second.RegistrationRequestId = uuid.NewString()
	second.Credential = []byte(strings.Repeat("Q", 32))
	second.Hostname = "TEST ONLY M306 second node"
	registered, e := f.service.Register(ctx, second)
	require.NoError(t, e)
	require.Equal(t, uint64(2), registered.NodeId)
	require.Equal(t, 400, posted(rows, registered.NodeId, second.Credential))
	own := usageproto.Row{ResourceType: "site", ResourceID: "99", Minute: rows[0].Minute, Requests: 1, BodyBytesOut: 4, BytesOut: 40, Status2xx: 1}
	require.Equal(t, 200, posted([]usageproto.Row{own}, registered.NodeId, second.Credential))
	drain()
	// Real replacement, then the original final totals: ES selects the latest PG revision.
	updated := append([]usageproto.Row(nil), rows...)
	for i := range updated {
		if updated[i].ResourceType == "site" && updated[i].ResourceID == "1" {
			updated[i].Requests++
			updated[i].Status2xx++
			updated[i].BodyBytesOut += 10
			updated[i].BytesOut += 20
		}
	}
	require.Equal(t, 200, posted(updated, 1, credential))
	drain()
	require.Equal(t, 200, posted(rows, 1, credential))
	drain()
	checkES(5)
	metricPage, e := esClient.LatestPage(ctx, "cdn-node-metric", "1", time.Now().Add(-time.Hour), time.Now().Add(time.Hour), "")
	require.NoError(t, e)
	require.Len(t, metricPage.Documents, 2)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_usage_minute").Scan(&count))
	require.Equal(t, 6, count)
	// Save only the passed dataset and original credentials/keys in private files.
	m306Write(t, filepath.Join(master, "node.json"), map[string]any{"node_id": agent.NodeID, "installation_id": agent.InstallationID, "credential": credential, "license_public": f.licensePublic})
	m306Write(t, filepath.Join(work, "result.json"), map[string]any{"usage_rows": count, "native_resource_minutes": len(rows), "metric_samples": len(metricPage.Documents), "lost_commit_response": lost.Load(), "original_identity_after_sigkill": true, "es_recovered": true})
	input, e := os.Open(archive)
	require.NoError(t, e)
	copyFile, e := os.OpenFile(filepath.Join(runtimeDir, "runtime.tar.gz"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	require.NoError(t, e)
	_, e = io.Copy(copyFile, input)
	require.NoError(t, e)
	require.NoError(t, input.Close())
	require.NoError(t, copyFile.Close())
	require.NoError(t, os.WriteFile(filepath.Join(work, "SUCCESS"), []byte("M3-06 full native TLS/HMAC + PG/Redis + ES recovery passed\n"), 0600))
	t.Logf("M3-06 actual native -> durable spool -> TLS/HMAC -> PG idempotency -> independent ES recovery: %d final rows, 2 metric samples; final dataset retained", count)
}

// M3-06: reopen the exact passed DB and credentials without registration, seeding
// or reconstructing usage. This is safe to run after review with read-only licensing.
func TestM306RetainedDatabaseReuse(t *testing.T) {
	if os.Getenv("CDN_M306_REUSE") != "1" {
		t.Skip("explicit retained reuse only")
	}
	depFile := os.Getenv("CDN_M306_DEPENDENCIES")
	work := filepath.Dir(depFile)
	_, e := os.Stat(filepath.Join(work, "SUCCESS"))
	require.NoError(t, e)
	var deps m306Dependencies
	m306Read(t, depFile, &deps)
	db, e := sql.Open("pgx", deps.DSN)
	require.NoError(t, e)
	driver := entsql.OpenDB(dialect.Postgres, db)
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	runner, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, runner.Check(t.Context(), db))
	var saved struct {
		NodeID        uint64 `json:"node_id"`
		Credential    []byte `json:"credential"`
		LicensePublic []byte `json:"license_public"`
	}
	m306Read(t, filepath.Join(work, "master/node.json"), &saved)
	defer clear(saved.Credential)
	keyring, e := appcrypto.NewKeyring("test-only", map[string][]byte{"test-only": bytes.Repeat([]byte{0x54}, 32)})
	require.NoError(t, e)
	license := data.NewLicenseRuntimeRepo(client, keyring, ed25519.PublicKey(saved.LicensePublic), func() (string, error) { return strings.Repeat("a", 64), nil }, "postgres", "https://test-only.invalid")
	cfg := bootstrap.NewContextWithParam(t.Context(), nil, &conf.Bootstrap{Data: &conf.Data{Database: &conf.Data_Database{Driver: "postgres"}}}, bLogger.NopLogger())
	customers := data.NewCustomerRepo(cfg, crud.NewEntClient[*ent.Client](client, driver), nil, keyring)
	customers.License = license
	system := data.NewSystemRepo(customers)
	nodes := data.NewNodeRepo(client, "postgres", license)
	agents := data.NewNodeAgentRepo(nodes, keyring, nil)
	metric := &data.NodeMetricRepo{System: system}
	usage := &data.UsageRepo{Agents: agents, Telemetry: metric, Sources: []data.UsageOwnershipSource{m306Ownership{}}}
	cache := redis.NewClient(&redis.Options{Addr: deps.RedisAddress, DB: 6, MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	service := &service.AgentService{Runtime: agents, Nonces: &data.AgentNonceCache{Client: cache}, Now: time.Now, UsageReports: &biz.Usage{Repository: usage, Now: time.Now}}
	license.InstallWriteGuard()
	handler, _, e := communicationRoutes(service, false)
	require.NoError(t, e)
	var rows []usageproto.Row
	m306Read(t, filepath.Join(work, "runtime/result/metering.json"), &rows)
	snapshot := func() string {
		var hash string
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT md5(string_agg(row_to_json(t)::text,'' ORDER BY node_id,resource_type,resource_id,minute)) FROM cdn_usage_minute t`).Scan(&hash))
		return hash
	}
	before := snapshot()
	tasks := client.Outbox.Query().CountX(t.Context())
	nodesBefore := client.Node.Query().CountX(t.Context())
	fixture := &machineFixture{request: &agentpb.RegisterRequest{Credential: saved.Credential}}
	raw, e := agentproto.Encode(usageproto.Request(rows))
	require.NoError(t, e)
	response := machineRequest(t, handler, fixture, "POST", "/agent/v1/usage", raw, saved.NodeID)
	require.Equal(t, 200, response.Code)
	require.Equal(t, before, snapshot())
	require.Equal(t, tasks, client.Outbox.Query().CountX(t.Context()))
	require.Equal(t, nodesBefore, client.Node.Query().CountX(t.Context()))
	var esPrivate m306ES
	m306Read(t, filepath.Join(work, "es/private.json"), &esPrivate)
	es := m306ESClient(t, esPrivate)
	start := time.Unix(rows[0].Minute, 0)
	page, e := es.LatestPage(t.Context(), "cdn-stat-minute", strconv.FormatUint(saved.NodeID, 10), start.Add(-time.Minute), start.Add(2*time.Minute), "")
	require.NoError(t, e)
	require.Len(t, page.Documents, 5)
	t.Log("Original DB, node HMAC/credential, six usage totals and task count retained; five logical ES rows reused without reseeding")
}
