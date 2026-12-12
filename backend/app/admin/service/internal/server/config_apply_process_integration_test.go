//go:build integration && agent_integration

package server

import (
	"bytes"
	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/internal/testtls"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// R-AGENT-04 / U-032: real PG/Redis, production TLS/HMAC handlers and independent Linux Agent.
// Timings include the actual two-second merge; no manually returned APPLIED or renderer stub.
func TestM304LinuxAgentConfigurationPublication(t *testing.T) {
	runConfigurationPublication(t, false)
}

// R-CFG-01: persisted overrides traverse the real outbox, signed download and Linux Agent.
func TestM309LinuxAgentScopedPublication(t *testing.T) {
	runConfigurationPublication(t, true)
}

func runConfigurationPublication(t *testing.T, scoped bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	repo := m302ProjectRoot(t)
	docker := newM302Docker(t)
	dsn, redisAddress := os.Getenv("CDN_M304_PG_DSN"), os.Getenv("CDN_M304_REDIS_ADDR")
	if (dsn == "") != (redisAddress == "") {
		t.Fatal("both external review dependencies must be supplied together")
	}
	if dsn == "" {
		pg := docker.create(nil, "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_USER=test_only_m304", "-e", "POSTGRES_DB=test_only_m304", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M304-database-password", "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24")
		docker.command("start", pg)
		dsn = "postgres://test_only_m304:TEST-ONLY-M304-database-password@" + docker.command("port", pg, "5432/tcp") + "/test_only_m304?sslmode=disable"
		rd := docker.create(nil, "-p", "127.0.0.1::6379", "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", "redis-server", "--save", "", "--appendonly", "no")
		docker.command("start", rd)
		redisAddress = docker.command("port", rd, "6379/tcp")
	}
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 50*time.Millisecond)
	driver := entsql.OpenDB(dialect.Postgres, db)
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	require.NoError(t, client.Schema.Create(ctx))
	cache := redis.NewClient(&redis.Options{Addr: redisAddress, MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.Eventually(t, func() bool { return cache.Ping(ctx).Err() == nil }, 10*time.Second, 50*time.Millisecond)
	work := os.Getenv("CDN_M304_REVIEW_DIR")
	if work == "" {
		work = t.TempDir()
	} else {
		require.NoError(t, os.MkdirAll(work, 0700))
	}
	f := newMachineFixture(t, crud.NewEntClient[*ent.Client](client, driver), "postgres", cache, filepath.Join(work, "artifacts"))
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := data.NewNodeConfigRepo(f.agents.Store, f.tasks.System, key)
	f.agents.Versions = configs
	f.service.Configurations = configs
	f.service.Registration.ConfigSigningPublicKey = public
	handler, _, err := communicationRoutes(f.service, false)
	require.NoError(t, err)
	material, err := testtls.Write(filepath.Join(work, "tls"), "host.docker.internal", "localhost")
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
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	build := exec.CommandContext(ctx, "go", "-C", filepath.Join(repo, "agent"), "build", "-tags=production", "-trimpath", "-ldflags=-X main.version=0.0.0-test-only-m304", "-o", filepath.Join(work, "cdn-agent"), "./cmd/cdn-agent")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	raw, err := build.CombinedOutput()
	require.NoError(t, err, "Agent build: %s", raw)
	check := exec.CommandContext(ctx, "python3", filepath.Join(repo, "edge/build/runtime.py"), "--cached-only")
	raw, err = check.CombinedOutput()
	require.NoError(t, err, "verified runtime: %s", raw)
	var images struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	raw, err = os.ReadFile(filepath.Join(repo, "edge/images.lock.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &images))
	image := ""
	for _, v := range images.RuntimeMatrix {
		if v.Name == "ubuntu:24.04" {
			image = v.Image
		}
	}
	require.NotEmpty(t, image)
	version, err := os.ReadFile(filepath.Join(repo, "edge/VERSION"))
	require.NoError(t, err)
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-"+strings.TrimSpace(string(version))+"-linux-amd64.tar.gz")
	ca, err := os.ReadFile(material.CAFile)
	require.NoError(t, err)
	block, _ := pem.Decode(ca)
	require.NotNil(t, block)
	fingerprint := sha256.Sum256(block.Bytes)
	cfg := map[string]any{"master_url": "https://host.docker.internal:" + port, "ca_file": "/fixture/tls/ca.pem", "ca_sha256": hex.EncodeToString(fingerprint[:]), "main_ip": "192.0.2.44", "root": "/fixture/agent", "edge_root": "/fixture/edge", "openresty_binary": "/runtime/cdn-openresty/bin/openresty"}
	// The filename returned by the TLS helper is authoritative; do not guess its basename.
	cfg["ca_file"] = "/fixture/tls/" + filepath.Base(material.CAFile)
	raw, err = json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(work, "agent.yaml"), raw, 0600))
	id := docker.create([]string{"CDN_AGENT_INSTALL_TOKEN=" + f.token}, "--platform", "linux/amd64", "-p", "127.0.0.1::80", "-p", "127.0.0.1::443", "--add-host", "host.docker.internal:host-gateway", "-v", work+":/fixture", "-v", archive+":/runtime.tar.gz:ro", "-e", "CDN_AGENT_INSTALL_TOKEN", image, "sh", "-c", "mkdir -p /runtime && tar -xzf /runtime.tar.gz -C /runtime && exec /fixture/cdn-agent --config /fixture/agent.yaml")
	docker.command("start", id)
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(docker.command("logs", id))
		}
	})
	// The Agent runs as root and keeps its state private (0700). On a Linux
	// host the bind mount keeps those owners, so hand the tree back to the test
	// user before t.TempDir removes it. The Agent container may already be
	// stopped by then, so a short-lived container of the same image does it.
	t.Cleanup(func() {
		owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
		if output, err := exec.Command("docker", "run", "--rm", "--platform", "linux/amd64", "-v", work+":/fixture", image, "chown", "-R", owner, "/fixture").CombinedOutput(); err != nil {
			t.Logf("return fixture ownership: %v: %s", err, output)
		}
	})
	require.Eventually(t, func() bool { return client.NodeAgent.Query().CountX(ctx) == 1 }, 20*time.Second, 50*time.Millisecond)
	n := client.Node.Query().OnlyX(ctx)
	require.NoError(t, client.Node.UpdateOneID(n.ID).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(ctx)) // M3-07 initialization remains separate.
	// Consume the durable task lifecycle using real merge/claim/build/finish, as the task process does.
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			if err := configs.Merge(workerCtx); err != nil {
				workerDone <- err
				return
			}
			job, err := configs.System.ClaimTask(workerCtx, time.Now(), []string{biz.ConfigBuildTask})
			if err != nil {
				workerDone <- err
				return
			}
			if job != nil {
				raw, err := configs.System.LoadTaskPayload(workerCtx, job)
				if err != nil {
					workerDone <- err
					return
				}
				var in biz.ConfigBuildInput
				err = json.Unmarshal(raw, &in)
				clear(raw)
				if err == nil {
					err = (biz.ConfigBuild{Repository: configs, Wakeup: f.tasks.Wakeup}).Execute(workerCtx, job, in)
				}
				if finish := configs.System.FinishTask(workerCtx, job, time.Now(), err, ""); finish != nil {
					workerDone <- finish
					return
				}
				if err != nil {
					workerDone <- err
					return
				}
			}
			select {
			case <-workerCtx.Done():
				workerDone <- nil
				return
			case <-ticker.C:
			}
		}
	}()
	t.Cleanup(func() {
		stopWorker()
		err := <-workerDone
		// Stopping can interrupt a merge or build mid-transaction; database/sql
		// then reports ErrTxDone rather than the context error.
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrTxDone) {
			t.Error(err)
		}
	})
	var timings []map[string]any
	for v := uint64(1); v <= 2; v++ {
		start := time.Now()
		if v == 1 {
			require.NoError(t, configs.RetryPublication(ctx, n.ID))
		} else if scoped {
			_, err = f.agents.Store.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "NGINX", Scope: "GLOBAL", ValuesJson: `{"server_header":"TEST-ONLY-M309","proxy_connect_timeout":75,"gzip_vary":false}`, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"values_json"}}}, 1)
			require.NoError(t, err)
		} else {
			current := client.Node.GetX(ctx, n.ID)
			_, err = f.agents.Store.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: current.Revision, Data: &pb.Node{Name: proto.String("TEST ONLY M304 updated")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
			require.NoError(t, err)
		}
		require.Eventually(t, func() bool {
			p, err := configs.GetPublication(ctx, n.ID)
			return err == nil && p.DesiredVersion == v && p.AppliedVersion == v && p.Status == "SYNCED"
		}, 10*time.Second, 25*time.Millisecond, "DB commit to real Agent APPLIED exceeded ten seconds")
		elapsed := time.Since(start)
		require.Less(t, elapsed, 10*time.Second)
		var stages map[string]time.Time
		require.Eventually(t, func() bool {
			// Read inside the container: the bundle directory is root-owned 0700.
			raw, err := exec.Command("docker", "exec", id, "cat", fmt.Sprintf("/fixture/agent/bundles/%d/timing.json", v)).Output()
			if err != nil {
				return false
			}
			// Stage JSON keys are explicit to avoid depending on Go field-name matching.
			var value map[string]json.RawMessage
			if json.Unmarshal(raw, &value) != nil {
				return false
			}
			stages = map[string]time.Time{}
			for _, name := range []string{"started_at", "downloaded_at", "rendered_at", "tested_at", "switched_at", "reloaded_at", "probed_at", "reported_at"} {
				var stamp time.Time
				if json.Unmarshal(value[name], &stamp) != nil || stamp.IsZero() {
					return false
				}
				stages[name] = stamp
			}
			return true
		}, time.Second, 10*time.Millisecond)
		previous := start
		for _, name := range []string{"started_at", "downloaded_at", "rendered_at", "tested_at", "switched_at", "reloaded_at", "probed_at", "reported_at"} {
			require.False(t, stages[name].Before(previous), "stage clock ordering: %s", name)
			previous = stages[name]
		}
		timings = append(timings, map[string]any{"version": v, "db_write_started_to_applied_ms": elapsed.Milliseconds(), "db_write_started_at": start.UTC(), "includes_real_merge": true, "agent_stages": stages})
	}
	require.NoError(t, configs.Result(ctx, n.ID, &agentpb.ConfigResultRequest{Version: 1, Status: "APPLIED"}))
	p, err := configs.GetPublication(ctx, n.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, p.AppliedVersion)
	require.EqualValues(t, 2, p.DesiredVersion)
	address := docker.command("port", id, "80/tcp")
	assertServing := func() {
		t.Helper()
		response, err := (&http.Client{Timeout: time.Second}).Get("http://" + address + "/")
		require.NoError(t, err)
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, 404, response.StatusCode)
		require.Contains(t, string(body), "域名未配置")
		require.Equal(t, "2", response.Header.Get("X-CDN-Config-Version"))
		if scoped {
			require.Equal(t, "TEST-ONLY-M309", response.Header.Get("Server"))
		}
	}
	assertServing()
	server.CloseClientConnections()
	server.Close()
	stopWorker()
	// Restart the production Agent with the master down and no installation token in its environment.
	docker.command("stop", "--time", "5", id)
	require.Equal(t, "0", docker.command("inspect", "--format", "{{.State.ExitCode}}", id))
	docker.remove(id)
	id = docker.create(nil, "--platform", "linux/amd64", "-p", "127.0.0.1::80", "-p", "127.0.0.1::443", "--add-host", "host.docker.internal:host-gateway", "-v", work+":/fixture", "-v", archive+":/runtime.tar.gz:ro", image, "sh", "-c", "mkdir -p /runtime && tar -xzf /runtime.tar.gz -C /runtime && exec /fixture/cdn-agent --config /fixture/agent.yaml --repair")
	docker.command("start", id)
	address = docker.command("port", id, "80/tcp")
	require.Eventually(t, func() bool {
		response, err := (&http.Client{Timeout: time.Second}).Get("http://" + address + "/")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == 404 && response.Header.Get("X-CDN-Config-Version") == "2"
	}, 10*time.Second, 50*time.Millisecond)
	assertServing()
	docker.command("stop", "--time", "5", id)
	require.Equal(t, "0", docker.command("inspect", "--format", "{{.State.ExitCode}}", id))
	registered := client.NodeAgent.Query().Where(nodeagent.NodeIDEQ(n.ID)).OnlyX(ctx)
	require.Contains(t, registered.Capabilities, "config.apply.v1")
	raw, err = json.MarshalIndent(map[string]any{"node_id": n.ID, "timings": timings, "desired": 2, "applied": 2, "offline_restart_served_last_good": true}, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(work, "result.json"), raw, 0600))
	private, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(work, "config-signing.pem"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0600))
	clear(private)
	for name, value := range map[string]ed25519.PublicKey{"license-public.pem": f.licensePublic, "catalog-public.pem": f.catalogPublic} {
		der, err := x509.MarshalPKIXPublicKey(value)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(work, name), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600))
	}
	raw, err = json.Marshal(map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": bytes.Repeat([]byte{0x54}, 32)}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(work, "test-only-master-keyring.json"), raw, 0600))
	clear(raw)
	t.Logf("M3-04 real Linux Agent, PostgreSQL/Redis and production TLS/HMAC routes passed; timings: %v", timings)
}
