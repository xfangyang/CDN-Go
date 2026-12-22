//go:build integration && agent_integration

package server

import (
	"bytes"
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
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/upgradebatch"
	mastertask "cdn-go/app/admin/service/internal/task"
	"cdn-go/internal/testtls"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	crud "github.com/tx7do/go-crud/entgo"
)

// R-NODE-07: real TLS/HMAC, PG/Redis, signed native Agent executables, independent recovery processes and OpenResty.
// The TEST ONLY runtime replaces systemd with real process supervision inside one disposable Linux container.
func TestM308LinuxAgentUpgradeRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Minute)
	defer cancel()
	repo := m302ProjectRoot(t)
	docker := newM302Docker(t)
	dsn, redisAddress := os.Getenv("CDN_M308_PG_DSN"), os.Getenv("CDN_M308_REDIS_ADDR")
	if (dsn == "") != (redisAddress == "") {
		t.Fatal("supply both isolated review dependencies or neither")
	}
	if dsn == "" {
		pg := docker.create(nil, "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_USER=test_only_m308", "-e", "POSTGRES_DB=test_only_m308", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M308-database-password", "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24")
		docker.command("start", pg)
		dsn = "postgres://test_only_m308:TEST-ONLY-M308-database-password@" + docker.command("port", pg, "5432/tcp") + "/test_only_m308?sslmode=disable"
		rd := docker.create(nil, "-p", "127.0.0.1::6379", "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", "redis-server", "--save", "", "--appendonly", "no")
		docker.command("start", rd)
		redisAddress = docker.command("port", rd, "6379/tcp")
	}
	db, e := sql.Open("pgx", dsn)
	require.NoError(t, e)
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 50*time.Millisecond)
	driver := entsql.OpenDB(dialect.Postgres, db)
	c := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	work := os.Getenv("CDN_M308_REVIEW_DIR")
	if work == "" {
		work = t.TempDir()
	}
	require.NoError(t, os.MkdirAll(work, 0700))
	if _, e = os.Stat(filepath.Join(work, "SUCCESS")); e == nil {
		require.Equal(t, 1, c.Node.Query().CountX(ctx))
		require.Equal(t, 3, c.UpgradeBatch.Query().CountX(ctx))
		require.Equal(t, 1, c.NodeConfigVersion.Query().CountX(ctx))
		require.Equal(t, "1.10.0", c.NodeAgent.Query().OnlyX(ctx).AgentVersion)
		require.Equal(t, 1, c.UpgradeBatch.Query().Where(upgradebatch.StatusEQ("SUCCEEDED")).CountX(ctx))
		require.Equal(t, 2, c.UpgradeBatch.Query().Where(upgradebatch.StatusEQ("FAILED")).CountX(ctx))
		return
	}
	require.NoError(t, c.Schema.Create(ctx))
	require.Zero(t, c.Node.Query().CountX(ctx), "refuse to reseed a nonempty candidate")
	cache := redis.NewClient(&redis.Options{Addr: redisAddress, MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.NoError(t, cache.Ping(ctx).Err())
	f := newMachineFixture(t, crud.NewEntClient[*ent.Client](c, driver), "postgres", cache, filepath.Join(work, "initial-artifacts"))
	public, private, e := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, e)
	configs := data.NewNodeConfigRepo(f.agents.Store, f.tasks.System, private)
	f.agents.Versions = configs
	f.service.Configurations = configs
	f.service.Registration.ConfigSigningPublicKey = public
	der, e := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(work, "TEST-ONLY-config-signing.pem"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600))
	versions := []string{"1.9.0", "1.10.0", "1.11.0"}
	for _, version := range versions {
		command := exec.CommandContext(ctx, "go", "-C", filepath.Join(repo, "agent"), "build", "-tags=integration,production", "-trimpath", "-ldflags=-X main.version="+version, "-o", filepath.Join(work, "TEST-ONLY-agent-"+version), "./internal/integration/upgrade-fixture")
		command.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
		raw, e := command.CombinedOutput()
		require.NoError(t, e, "TEST ONLY Agent build: %s", raw)
	}
	catalog, keyFile := m308NativeCatalog(t, work, versions)
	upgrades := data.NewNodeUpgradeRepo(f.agents.Store, f.tasks.System, catalog)
	upgrades.InitialArtifacts = f.agents
	f.service.Upgrades = upgrades
	f.service.Artifacts = upgrades
	handler, _, e := communicationRoutes(f.service, false)
	require.NoError(t, e)
	material, e := testtls.Write(filepath.Join(work, "tls"), "host.docker.internal", "localhost")
	require.NoError(t, e)
	pair, e := tls.LoadX509KeyPair(material.CertFile, material.KeyFile)
	require.NoError(t, e)
	server := httptest.NewUnstartedServer(handler)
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
	fingerprint := sha256.Sum256(block.Bytes)
	for _, part := range []string{"agent", "agent/bin"} {
		require.NoError(t, os.MkdirAll(filepath.Join(work, part), 0700))
	}
	source, e := os.ReadFile(filepath.Join(work, "TEST-ONLY-agent-1.9.0"))
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(work, "agent/bin/cdn-agent"), source, 0700))
	cfg := map[string]any{"master_url": "https://host.docker.internal:" + port, "ca_file": "/fixture/tls/" + filepath.Base(material.CAFile), "ca_sha256": hex.EncodeToString(fingerprint[:]), "main_ip": "192.0.2.88", "root": "/fixture/agent", "edge_root": "/fixture/edge", "openresty_binary": "/runtime/cdn-openresty/bin/openresty", "release_public_key_file": "/fixture/" + filepath.Base(keyFile), "release_version": "1.9.0"}
	raw, e := json.Marshal(cfg)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(work, "agent.yaml"), raw, 0600))
	check := exec.CommandContext(ctx, "python3", filepath.Join(repo, "edge/build/runtime.py"), "--cached-only")
	raw, e = check.CombinedOutput()
	require.NoError(t, e, "verified runtime required: %s", raw)
	version, e := os.ReadFile(filepath.Join(repo, "edge/VERSION"))
	require.NoError(t, e)
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-"+strings.TrimSpace(string(version))+"-linux-amd64.tar.gz")
	var images struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	raw, e = os.ReadFile(filepath.Join(repo, "edge/images.lock.json"))
	require.NoError(t, e)
	require.NoError(t, json.Unmarshal(raw, &images))
	image := ""
	for _, v := range images.RuntimeMatrix {
		if v.Name == "ubuntu:24.04" {
			image = v.Image
		}
	}
	require.NotEmpty(t, image)
	id := docker.create([]string{"CDN_AGENT_INSTALL_TOKEN=" + f.token}, "--init", "--platform", "linux/amd64", "--add-host", "host.docker.internal:host-gateway", "-v", work+":/fixture", "-v", archive+":/runtime.tar.gz:ro", "-e", "CDN_AGENT_INSTALL_TOKEN", image, "sh", "-c", "mkdir -p /runtime && tar -xzf /runtime.tar.gz -C /runtime && { /fixture/agent/bin/cdn-agent --config /fixture/agent.yaml & }; exec sleep infinity")
	docker.command("start", id)
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(docker.command("logs", id))
			if raw, e := m308ReadIn(id, "agent/state/TEST-ONLY-process.log"); e == nil {
				t.Log(string(raw))
			}
		}
	})
	require.Eventually(t, func() bool { return c.Node.Query().CountX(ctx) == 1 }, 25*time.Second, 50*time.Millisecond)
	n := c.Node.Query().OnlyX(ctx)
	require.NoError(t, c.Node.UpdateOneID(n.ID).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(ctx))
	registry := mastertask.NewRegistry()
	require.NoError(t, registry.Register(biz.NodeUpgradeTask, upgrades.Execute))
	require.NoError(t, registry.Register(biz.ConfigBuildTask, func(ctx context.Context, j *biz.TaskJob) error {
		raw, e := f.tasks.System.LoadTaskPayload(ctx, j)
		if e != nil {
			return e
		}
		defer clear(raw)
		var in biz.ConfigBuildInput
		if e = json.Unmarshal(raw, &in); e != nil {
			return e
		}
		return (biz.ConfigBuild{Repository: configs, Wakeup: f.tasks.Wakeup}).Execute(ctx, j, in)
	}))
	runner := mastertask.NewRunner(f.tasks.System, registry)
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		for {
			if workerCtx.Err() != nil {
				done <- nil
				return
			}
			if e := configs.Merge(workerCtx); e != nil {
				done <- e
				return
			}
			if e := upgrades.Reconcile(workerCtx); e != nil {
				done <- e
				return
			}
			j, e := f.tasks.System.ClaimTask(workerCtx, time.Now(), []string{biz.ConfigBuildTask, biz.NodeUpgradeTask})
			if e != nil {
				done <- e
				return
			}
			if j != nil {
				e = runner.Run(workerCtx, j)
				var expected *biz.TaskExecutionError
				if e != nil && !errors.As(e, &expected) {
					done <- e
					return
				}
			}
			select {
			case <-workerCtx.Done():
				done <- nil
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() {
		stop()
		if e := <-done; e != nil && !errors.Is(e, context.Canceled) {
			t.Error(e)
		}
	})
	require.NoError(t, configs.RetryPublication(ctx, n.ID))
	require.Eventually(t, func() bool { p, e := configs.GetPublication(ctx, n.ID); return e == nil && p.AppliedVersion == 1 }, 15*time.Second, 50*time.Millisecond)
	identity, e := m308ReadIn(id, "agent/state/identity.json")
	require.NoError(t, e)
	credential, e := m308ReadIn(id, "agent/conf/credential")
	require.NoError(t, e)
	defer clear(credential)
	// Kill the only original helper immediately after replacing/stopping the old daemon; the new daemon re-launches saved recovery.
	require.NoError(t, m308WriteIn(id, "agent/TEST-ONLY-crash-after-switch", "TEST ONLY"))
	first, e := upgrades.Create(ctx, &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.10.0", NodeIds: []uint64{n.ID}})
	require.NoError(t, e)
	waitPlan := func(id uint64, status string, timeout time.Duration) *pb.NodeUpgrade {
		t.Helper()
		var result *pb.NodeUpgrade
		require.Eventually(t, func() bool {
			p, e := upgrades.Get(ctx, id)
			if e == nil && p.Status == status {
				result = p
				return true
			}
			return false
		}, timeout, 200*time.Millisecond)
		return result
	}
	failed := waitPlan(first.Id, "FAILED", 75*time.Second)
	require.Equal(t, "ROLLED_BACK", failed.Targets[0].Status)
	second, e := upgrades.Create(ctx, &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.10.0", NodeIds: []uint64{n.ID}})
	require.NoError(t, e)
	observing := waitPlan(second.Id, "OBSERVING", 45*time.Second)
	require.NotNil(t, observing.CanaryHealthyAt)
	t.Log("real candidate healthy; observing five uninterrupted minutes")
	passed := waitPlan(second.Id, "SUCCEEDED", 6*time.Minute)
	require.GreaterOrEqual(t, passed.CompletedAt.AsTime().Sub(passed.CanaryHealthyAt.AsTime()), 5*time.Minute)
	require.Eventually(t, func() bool {
		p, e := upgrades.Get(ctx, second.Id)
		return e == nil && p.Targets[0].Status == "SUCCEEDED"
	}, 15*time.Second, 100*time.Millisecond)
	require.NoError(t, m308WriteIn(id, "agent/TEST-ONLY-fail-1.11.0", "TEST ONLY"))
	third, e := upgrades.Create(ctx, &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.11.0", NodeIds: []uint64{n.ID}})
	require.NoError(t, e)
	last := waitPlan(third.Id, "FAILED", 75*time.Second)
	require.Equal(t, "ROLLED_BACK", last.Targets[0].Status)
	require.Equal(t, "1.10.0", last.Targets[0].RollbackVersion)
	// R-NODE-07: the one healthy upgrade republishes the configuration so the new edge
	// scripts run, which moves applied_version on; everything naming the node stays.
	require.Eventually(t, func() bool { p, e := configs.GetPublication(ctx, n.ID); return e == nil && p.AppliedVersion == 2 }, 15*time.Second, 100*time.Millisecond)
	var before, after map[string]any
	require.NoError(t, json.Unmarshal(identity, &before))
	require.NoError(t, json.Unmarshal(m308FixtureRead(t, id, "agent/state/identity.json"), &after))
	require.Equal(t, "1", before["applied_version"])
	require.Equal(t, "2", after["applied_version"])
	delete(before, "applied_version")
	delete(after, "applied_version")
	require.Equal(t, before, after)
	require.True(t, bytes.Equal(credential, m308FixtureRead(t, id, "agent/conf/credential")), "credential retained; bytes are never printed")
	require.Equal(t, 1, c.Node.Query().CountX(ctx))
	require.Equal(t, 1, c.NodeAgent.Query().CountX(ctx))
	actual := docker.command("exec", id, "/fixture/agent/bin/cdn-agent", "--version")
	require.Equal(t, "1.10.0", actual)
	require.NoError(t, os.WriteFile(filepath.Join(work, "SUCCESS"), []byte("TEST ONLY: native TLS/PG canary observation, SIGKILL recovery and startup failure rollback passed\n"), 0600))
	raw, e = json.MarshalIndent(map[string]any{"node_id": n.ID, "plans": []uint64{first.Id, second.Id, third.Id}, "observed_seconds": passed.CompletedAt.AsTime().Sub(passed.CanaryHealthyAt.AsTime()).Seconds(), "current_version": actual}, "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(work, "result.json"), raw, 0600))
}
func m308Read(t *testing.T, path string) []byte {
	t.Helper()
	raw, e := os.ReadFile(path)
	require.NoError(t, e)
	return raw
}

// The fixture Agent runs as root and keeps its state private (0700), so on a
// Linux host the test reads and drops markers through the running container.
func m308FixtureRead(t *testing.T, id, rel string) []byte {
	t.Helper()
	raw, e := m308ReadIn(id, rel)
	require.NoError(t, e)
	return raw
}
func m308ReadIn(id, rel string) ([]byte, error) {
	raw, e := exec.Command("docker", "exec", id, "cat", "/fixture/"+rel).Output()
	if e != nil {
		return nil, fmt.Errorf("read fixture %s: %w", rel, e)
	}
	return raw, nil
}
func m308WriteIn(id, rel, content string) error {
	command := exec.Command("docker", "exec", "-i", id, "sh", "-c", `umask 077 && cat > "$1"`, "sh", "/fixture/"+rel)
	command.Stdin = strings.NewReader(content)
	if raw, e := command.CombinedOutput(); e != nil {
		return fmt.Errorf("write fixture %s: %w: %s", rel, e, raw)
	}
	return nil
}
func m308NativeCatalog(t *testing.T, work string, versions []string) (*nodeartifacts.Catalog, string) {
	t.Helper()
	public, private, e := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, e)
	der, e := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, e)
	keyFile := filepath.Join(work, "TEST-ONLY-release-public.pem")
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600))
	der, e = x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(work, "TEST-ONLY-release-private.pem"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600))
	root := filepath.Join(work, "signed-artifacts")
	require.NoError(t, os.MkdirAll(root, 0700))
	catalog := nodeartifacts.Config{}
	for _, v := range versions {
		dir := filepath.Join(root, v)
		require.NoError(t, os.MkdirAll(dir, 0700))
		minimum := "1.9.0"
		if v == "1.11.0" {
			minimum = "1.10.0"
		}
		m := licenseproto.ReleaseManifest{Schema: "v1", Version: v, MinimumUpgradeVersion: minimum, Channel: "trial", PublishedAt: "2026-10-22T00:00:00Z"}
		for _, name := range []string{"TEST-ONLY-agent", "TEST-ONLY-openresty.txt", "TEST-ONLY-filebeat.txt"} {
			raw := []byte("TEST ONLY inert component; runtime supplied separately\n")
			if name == "TEST-ONLY-agent" {
				raw = m308Read(t, filepath.Join(work, "TEST-ONLY-agent-"+v))
			}
			hash := sha256.Sum256(raw)
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), raw, 0600))
			m.Files = append(m.Files, licenseproto.ReleaseFile{Name: name, SHA256: hex.EncodeToString(hash[:]), Size: int64(len(raw))})
		}
		signed, e := licenseproto.SignRelease(m, private)
		require.NoError(t, e)
		raw, e := json.Marshal(signed)
		require.NoError(t, e)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
		catalog.Releases = append(catalog.Releases, nodeartifacts.Entry{Version: v, Components: nodeartifacts.Components{Agent: "TEST-ONLY-agent", OpenResty: "TEST-ONLY-openresty.txt", Filebeat: "TEST-ONLY-filebeat.txt"}})
	}
	raw, e := json.Marshal(catalog)
	require.NoError(t, e)
	file := filepath.Join(root, "catalog.json")
	require.NoError(t, os.WriteFile(file, raw, 0600))
	c, e := nodeartifacts.Load(file, public)
	require.NoError(t, e)
	return c, keyFile
}
