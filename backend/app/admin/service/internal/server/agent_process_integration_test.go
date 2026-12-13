//go:build integration && agent_integration

package server

import (
	"bytes"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/internal/testtls"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	crud "github.com/tx7do/go-crud/entgo"
)

type m302Docker struct {
	t     *testing.T
	ids   map[string]bool
	label string
}

func newM302Docker(t *testing.T) *m302Docker {
	d := &m302Docker{t: t, ids: map[string]bool{}, label: fmt.Sprintf("test-only-m302-%d", time.Now().UnixNano())}
	t.Cleanup(func() {
		for id, active := range d.ids {
			if !active {
				continue
			}
			command := exec.Command("docker", "rm", "-f", "--volumes", id)
			if output, err := command.CombinedOutput(); err != nil {
				t.Errorf("remove owned M302 fixture container: %v: %s", err, output)
			}
		}
	})
	return d
}
func (d *m302Docker) command(args ...string) string {
	d.t.Helper()
	output, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(d.t, err, "Docker fixture operation: %s", output)
	return strings.TrimSpace(string(output))
}
func (d *m302Docker) create(env []string, args ...string) string {
	d.t.Helper()
	command := exec.Command("docker", append([]string{"create", "--label", "cdn-go.agent.test=" + d.label}, args...)...)
	command.Env = append(os.Environ(), env...)
	// Only stdout carries the ID; an uncached image adds pull progress on stderr.
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	require.NoError(d.t, err, "create owned Agent fixture: %s%s", output, stderr.String())
	id := strings.TrimSpace(string(output))
	require.Regexp(d.t, "^[0-9a-f]{64}$", id, "docker create returned no container ID")
	d.ids[id] = true
	// Fixtures run as root and leave private (0700) state in writable bind
	// mounts. On a Linux host those keep their root owner, so hand them back to
	// the test user before t.TempDir removes them. Registered here, this runs
	// before the cleanup of any directory created earlier in the test.
	if sources := writableBindSources(args); len(sources) > 0 {
		image := d.command("inspect", "--format", "{{.Config.Image}}", id)
		d.t.Cleanup(func() {
			for _, source := range sources {
				d.chown(image, source)
			}
		})
	}
	return id
}

// writableBindSources lists the host side of every bind mount that is not read-only.
func writableBindSources(args []string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-v", "--volume":
			parts := strings.Split(args[i+1], ":")
			if len(parts) >= 2 && filepath.IsAbs(parts[0]) && (len(parts) < 3 || !slices.Contains(strings.Split(parts[2], ","), "ro")) {
				out = append(out, parts[0])
			}
		case "--mount":
			fields := map[string]string{}
			readonly := false
			for _, field := range strings.Split(args[i+1], ",") {
				key, value, _ := strings.Cut(field, "=")
				fields[key] = value
				readonly = readonly || key == "readonly" || key == "ro"
			}
			if fields["type"] == "bind" && fields["src"] != "" && !readonly {
				out = append(out, fields["src"])
			}
		}
	}
	return out
}

// chown returns a bind-mounted host path to the test user, using a short-lived
// container because the fixture container may already be stopped or removed.
func (d *m302Docker) chown(image, source string) {
	if info, err := os.Stat(source); err != nil || !info.IsDir() {
		return
	}
	owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	if output, err := exec.Command("docker", "run", "--rm", "--platform", "linux/amd64", "-v", source+":/owned", image, "chown", "-R", owner, "/owned").CombinedOutput(); err != nil {
		d.t.Logf("return fixture ownership of %s: %v: %s", source, err, output)
	}
}

// readAsRoot reads a file the root-run fixture keeps private in a bind mount.
func (d *m302Docker) readAsRoot(image, path string) ([]byte, error) {
	output, err := exec.Command("docker", "run", "--rm", "--platform", "linux/amd64", "-v", filepath.Dir(path)+":/owned:ro", image, "cat", "/owned/"+filepath.Base(path)).Output()
	if err != nil {
		return nil, fmt.Errorf("read %s as root: %w", path, err)
	}
	return output, nil
}
func (d *m302Docker) remove(id string) {
	d.t.Helper()
	d.command("rm", "-f", "--volumes", id)
	d.ids[id] = false
}
func m302ProjectRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Dir(file)
	for i := 0; i < 9; i++ {
		if _, err := os.Stat(filepath.Join(root, "agent/go.mod")); err == nil {
			return root
		}
		root = filepath.Dir(root)
	}
	t.Fatal("repository root not found")
	return ""
}

// This is invoked by agent's integration suite, using production handlers and real dependencies.
// No placeholder HTTP backend, registration implementation, or metrics source is substituted. / 真实进程恢复。
func TestM302LinuxAgentLostRegistrationResponseAndRecovery(t *testing.T) {
	if testing.Short() {
		t.Fatal("M3-02 process acceptance requires the full integration command")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	repo := m302ProjectRoot(t)
	docker := newM302Docker(t)
	pg := docker.create(nil, "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_USER=test_only_m302", "-e", "POSTGRES_DB=test_only_m302", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M302-database-password", "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24")
	docker.command("start", pg)
	address := docker.command("port", pg, "5432/tcp")
	db, err := sql.Open("pgx", "postgres://test_only_m302:TEST-ONLY-M302-database-password@"+address+"/test_only_m302?sslmode=disable")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 20*time.Second, 50*time.Millisecond)
	driver := entsql.OpenDB(dialect.Postgres, db)
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	require.NoError(t, client.Schema.Create(ctx))
	wrapper := crud.NewEntClient[*ent.Client](client, driver)
	redisID := docker.create(nil, "-p", "127.0.0.1::6379", "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", "redis-server", "--save", "", "--appendonly", "no")
	docker.command("start", redisID)
	cache := redis.NewClient(&redis.Options{Addr: docker.command("port", redisID, "6379/tcp"), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.Eventually(t, func() bool { return cache.Ping(ctx).Err() == nil }, 10*time.Second, 50*time.Millisecond)
	fixture := newMachineFixture(t, wrapper, "postgres", cache)
	handler, _, err := communicationRoutes(fixture.service, false)
	require.NoError(t, err)
	material, err := testtls.Write(filepath.Join(t.TempDir(), "tls"), "host.docker.internal", "localhost")
	require.NoError(t, err)
	pair, err := tls.LoadX509KeyPair(material.CertFile, material.KeyFile)
	require.NoError(t, err)
	var drop atomic.Bool
	drop.Store(true)
	committed := make(chan struct{}, 1)
	pollStarted := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agent/v1/register" && drop.Load() {
			result := httptest.NewRecorder()
			handler.ServeHTTP(result, r)
			if result.Code == 200 {
				select {
				case committed <- struct{}{}:
				default:
				}
				connection, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				if err = connection.Close(); err != nil {
					t.Error(err)
				}
				return
			}
			for key, values := range result.Header() {
				w.Header()[key] = values
			}
			w.WriteHeader(result.Code)
			if _, err := w.Write(result.Body.Bytes()); err != nil {
				t.Error(err)
			}
			return
		}
		if r.URL.Path == "/agent/v1/tasks" {
			select {
			case pollStarted <- struct{}{}:
			default:
			}
		}
		handler.ServeHTTP(w, r)
	}))
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	require.NoError(t, err)
	require.NoError(t, server.Listener.Close())
	server.Listener = listener
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	server.StartTLS()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	require.NoError(t, err)
	work := t.TempDir()
	binary := filepath.Join(work, "cdn-agent")
	build := exec.CommandContext(ctx, "go", "-C", filepath.Join(repo, "agent"), "build", "-tags=production", "-trimpath", "-ldflags=-X main.version=0.0.0-test-only-m302", "-o", binary, "./cmd/cdn-agent")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "build current Linux Agent: %s", output)
	runtimeCheck := exec.CommandContext(ctx, "python3", filepath.Join(repo, "edge/build/runtime.py"), "--cached-only")
	output, err = runtimeCheck.CombinedOutput()
	if err != nil {
		t.Fatalf("verified runtime cache required (run make edge-build): %v: %s", err, output)
	}
	versionRaw, err := os.ReadFile(filepath.Join(repo, "edge/VERSION"))
	require.NoError(t, err)
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-"+strings.TrimSpace(string(versionRaw))+"-linux-amd64.tar.gz")
	var images struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	imageRaw, err := os.ReadFile(filepath.Join(repo, "edge/images.lock.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(imageRaw, &images))
	image := ""
	for _, item := range images.RuntimeMatrix {
		if item.Name == "ubuntu:24.04" {
			image = item.Image
		}
	}
	require.NotEmpty(t, image)
	caRaw, err := os.ReadFile(material.CAFile)
	require.NoError(t, err)
	caBlock, _ := pem.Decode(caRaw)
	require.NotNil(t, caBlock)
	fingerprint := sha256.Sum256(caBlock.Bytes)
	ca := filepath.Join(work, "TEST-ONLY-ca.pem")
	require.NoError(t, os.WriteFile(ca, caRaw, 0600))
	root := filepath.Join(work, "agent-state")
	require.NoError(t, os.Mkdir(root, 0700))
	configuration := map[string]any{"master_url": "https://host.docker.internal:" + port, "ca_file": "/fixture/TEST-ONLY-ca.pem", "ca_sha256": hex.EncodeToString(fingerprint[:]), "main_ip": "192.0.2.30", "root": "/agent", "openresty_binary": "/runtime/cdn-openresty/bin/openresty"}
	configRaw, err := json.Marshal(configuration)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(work, "agent.yaml"), configRaw, 0600))
	launch := func(repair bool) string {
		env := []string{}
		args := []string{"--platform", "linux/amd64", "--hostname", "TEST-ONLY-M302-agent", "--add-host", "host.docker.internal:host-gateway", "--mount", "type=bind,src=" + work + ",dst=/fixture,readonly", "--mount", "type=bind,src=" + root + ",dst=/agent", "--mount", "type=bind,src=" + archive + ",dst=/runtime.tar.gz,readonly"}
		if !repair {
			env = append(env, "CDN_AGENT_INSTALL_TOKEN="+fixture.token)
			args = append(args, "-e", "CDN_AGENT_INSTALL_TOKEN")
		}
		command := "mkdir -p /runtime && tar -xzf /runtime.tar.gz -C /runtime && exec /fixture/cdn-agent --config /fixture/agent.yaml"
		if repair {
			command += " --repair"
		}
		args = append(args, image, "sh", "-c", command)
		id := docker.create(env, args...)
		docker.command("start", id)
		t.Cleanup(func() {
			if docker.ids[id] {
				docker.command("stop", "--time", "5", id)
			}
		})
		return id
	}
	first := launch(false)
	select {
	case <-committed:
	case <-ctx.Done():
		t.Fatal("Agent did not complete its first real registration transaction")
	}
	docker.command("kill", "--signal", "KILL", first)
	var before struct {
		InstallationID string `json:"installation_id"`
		RequestID      string `json:"request_id"`
		NodeID         uint64 `json:"node_id,string"`
		Pending        string `json:"pending_ciphertext"`
	}
	raw, err := docker.readAsRoot(image, filepath.Join(root, "state/identity.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &before))
	require.Zero(t, before.NodeID)
	require.NotEmpty(t, before.Pending)
	credential, err := docker.readAsRoot(image, filepath.Join(root, "conf/credential"))
	require.NoError(t, err)
	defer clear(credential)
	require.Equal(t, 1, client.Node.Query().CountX(ctx))
	saved := client.NodeAgent.Query().OnlyX(ctx)
	require.Equal(t, before.InstallationID, saved.InstallationID)
	require.Equal(t, before.RequestID, saved.RegistrationRequestID)
	docker.remove(first)
	drop.Store(false)
	repaired := launch(true)
	require.Eventually(t, func() bool {
		a, e := client.NodeAgent.Query().Where(nodeagent.NodeIDEQ(saved.NodeID)).Only(ctx)
		return e == nil && a.LastHeartbeatAt != nil && a.Metrics != nil && a.Metrics.MemoryTotalBytes > 0
	}, 25*time.Second, 50*time.Millisecond, "real Agent did not resume and report real host metrics")
	raw, err = docker.readAsRoot(image, filepath.Join(root, "state/identity.json"))
	require.NoError(t, err)
	var after struct {
		InstallationID string `json:"installation_id"`
		RequestID      string `json:"request_id"`
		NodeID         uint64 `json:"node_id,string"`
		Pending        string `json:"pending_ciphertext"`
	}
	require.NoError(t, json.Unmarshal(raw, &after))
	require.Equal(t, saved.NodeID, after.NodeID)
	require.Equal(t, before.InstallationID, after.InstallationID)
	require.Equal(t, before.RequestID, after.RequestID)
	require.Empty(t, after.Pending)
	require.Equal(t, 1, client.Node.Query().CountX(ctx))
	require.Equal(t, 1, client.NodeAgent.Query().CountX(ctx))
	require.Zero(t, client.NodeIP.Query().CountX(ctx))
	row := client.Node.GetX(ctx, saved.NodeID)
	require.Equal(t, node.StatusPENDING_INIT, row.Status)
	require.Equal(t, "192.0.2.30", row.MainIP)
	require.NoError(t, client.Node.UpdateOneID(saved.NodeID).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(ctx)) // Isolated fixture transition; M3-07 remains unimplemented.
	select {
	case <-pollStarted:
	case <-ctx.Done():
		t.Fatal("Agent did not open the task long poll")
	}
	taskID, err := fixture.tasks.Queue(ctx, saved.NodeID, "TEST-ONLY-M302-PROCESS-TASK", "UPGRADE_EDGE", []byte(`{"TEST ONLY":"no executor"}`), biz.TaskOptions{})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		job, e := client.Outbox.Get(ctx, taskID)
		return e == nil && job.Status == outbox.StatusFAILED && job.LastError == "UNSUPPORTED_TASK"
	}, 5*time.Second, 25*time.Millisecond, "task notification waited for the 15-second heartbeat")
	task := client.NodeTask.GetX(ctx, taskID)
	require.True(t, strings.HasPrefix(task.ResultCiphertext, "enc:v1:"))
	// Real OpenResty parses a minimal isolated configuration; this is not M3-04 rendering or M6 traffic acceptance.
	docker.command("exec", repaired, "sh", "-c", "mkdir -p /tmp/m302-probe/logs && printf 'user nobody nogroup; pid /tmp/m302-probe/nginx.pid; error_log stderr; events {} http { server { listen 127.0.0.1:18888; return 200; } }' > /tmp/m302-probe/nginx.conf && /runtime/cdn-openresty/nginx/sbin/nginx -p /tmp/m302-probe/ -c nginx.conf -t")
	previousHeartbeat := *client.NodeAgent.Query().OnlyX(ctx).LastHeartbeatAt
	docker.command("stop", "--time", "5", repaired)
	logs := docker.command("logs", repaired)
	require.False(t, strings.Contains(logs, fixture.token), "logs leaked the temporary install token")
	require.False(t, bytes.Contains([]byte(logs), credential), "logs leaked the node credential")
	require.False(t, strings.Contains(logs, base64.StdEncoding.EncodeToString(credential)), "logs leaked the wire-encoded node credential")
	docker.command("start", repaired)
	require.Eventually(t, func() bool {
		a, e := client.NodeAgent.Query().Only(ctx)
		return e == nil && a.LastHeartbeatAt != nil && a.LastHeartbeatAt.After(previousHeartbeat)
	}, 20*time.Second, 50*time.Millisecond)
	docker.command("stop", "--time", "5", repaired)
	require.Equal(t, "0", docker.command("inspect", "--format", "{{.State.ExitCode}}", repaired))
	require.Equal(t, 1, client.Node.Query().CountX(ctx))
	// R-AGENT-03: an existing unit blocks a fresh identity even without network access.
	blocked := docker.create(nil, "--platform", "linux/amd64", "--network", "none", "--mount", "type=bind,src="+work+",dst=/fixture,readonly", image, "sh", "-c", "mkdir -p /etc/systemd/system && touch /etc/systemd/system/cdn-agent.service && exec /fixture/cdn-agent --config /fixture/agent.yaml")
	docker.command("start", blocked)
	require.Equal(t, "1", docker.command("wait", blocked))
	require.Contains(t, docker.command("logs", blocked), "AGENT_EXISTING_SYSTEMD_UNIT")
	require.Equal(t, 1, client.Node.Query().CountX(ctx))
	t.Log("M3-02: real PostgreSQL/Redis, Linux Agent, post-commit lost response, SIGKILL, repair, real metrics, immediate task wakeup, encrypted result and OpenResty -t passed")
}

// Only writable host bind mounts are handed back after a fixture run.
func TestM302WritableBindSources(t *testing.T) {
	got := writableBindSources([]string{"--platform", "linux/amd64", "-v", "/w:/fixture", "-v", "/a.tgz:/r.tgz:ro", "-v", "/z:/z:rw,z",
		"--mount", "type=bind,src=/s,dst=/agent", "--mount", "type=bind,src=/r,dst=/fixture,readonly", "--tmpfs", "/run", "image"})
	require.Equal(t, []string{"/w", "/z", "/s"}, got)
}
