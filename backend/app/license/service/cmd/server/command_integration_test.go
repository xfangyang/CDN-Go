//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	entMigrate "cdn-go/app/license/service/internal/data/ent/migrate"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const licenseProcessApplication = "cdn-go-license-process-test"

// M0-06：独立二进制重复迁移、公开健康入口和主控数据库隔离。 / Verify repeatable migrations, public health and master database isolation through the real executable.
func TestM006LicenseProcessIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	binary := filepath.Join(t.TempDir(), "cdn-license")
	build := licenseTestCommand(ctx, nil, "go", "build", "-tags=production", "-o", binary, ".")
	require.NoError(t, build.Run(), "build the isolated license executable")

	licenseDB, masterDB, licenseDSN, masterDSN := licenseProcessPostgres(t, ctx)
	_, err := masterDB.ExecContext(ctx, `CREATE TABLE public.master_sentinel(id integer PRIMARY KEY, value text NOT NULL);
INSERT INTO public.master_sentinel VALUES (1, 'test-only-master-sentinel');
CREATE TABLE public.cdn_schema_migrations(position bigint PRIMARY KEY, name text NOT NULL, checksum text NOT NULL);
INSERT INTO public.cdn_schema_migrations VALUES (1, '0001_test_only_master.sql', 'test-only-master-history');`)
	require.NoError(t, err)
	// 主控历史不能被授权服务接受。 / License cannot accept master migration history.
	masterBefore := licenseMasterSnapshot(t, ctx, masterDB)
	// M0 的合法空历史升级为 M1 初始模型。 / Upgrade the valid M0 empty history.
	_, err = licenseDB.ExecContext(ctx, `CREATE TABLE lic_schema_migrations(position bigint PRIMARY KEY, name text NOT NULL UNIQUE, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	require.NoError(t, err)
	address := licenseTestAddress(t)
	configDir := t.TempDir()
	writeLicenseProcessConfig(t, configDir, licenseDSN, address)
	env := licenseProcessEnvironment(masterDSN, "")
	require.NoError(t, licenseTestCommand(ctx, env, binary, "migrate", "--conf", configDir).Run(), "migrate using the license configuration")
	assertLicenseSchema(t, ctx, licenseDB, false)

	// 环境覆盖必须只认授权中心前缀，且不依赖 Redis。 / Only the license environment prefix may override configuration, without relying on Redis.
	writeLicenseProcessConfig(t, configDir, "postgres://test_only_user:test-only-unused-password@127.0.0.1:0/test_only_unavailable?sslmode=disable", address)
	env = licenseProcessEnvironment(masterDSN, licenseDSN)
	for range 2 {
		require.NoError(t, licenseTestCommand(ctx, env, binary, "migrate", "--conf", configDir).Run(), "repeat migration using the license environment")
	}
	assertLicenseSchema(t, ctx, licenseDB, false)
	require.Equal(t, masterBefore, licenseMasterSnapshot(t, ctx, masterDB))

	// M1-01：迁移不需要数据密钥，但 api/task 必须缺钥即失败。
	// Migrations need no data key; API/task must fail closed without one.
	for _, mode := range []string{"api", "task", "initialize"} {
		startCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		command := licenseTestCommand(startCtx, append(append([]string(nil), env...), "CDN_LICENSE_KEYS_FILE="+filepath.Join(t.TempDir(), "absent.json")), binary, mode, "--conf", configDir)
		var output bytes.Buffer
		command.Stdout, command.Stderr = &output, &output
		err := command.Run()
		require.Error(t, err)
		require.NoError(t, startCtx.Err())
		require.Contains(t, output.String(), "encryption key file is unavailable")
		stop()
	}
	key := make([]byte, 32)
	_, err = rand.Read(key)
	require.NoError(t, err)
	keyJSON, err := json.Marshal(map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}})
	require.NoError(t, err)
	keyFile := filepath.Join(t.TempDir(), "test-only-keys.json")
	require.NoError(t, os.WriteFile(keyFile, keyJSON, 0600))
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(signingKey)
	require.NoError(t, err)
	signingFile := filepath.Join(t.TempDir(), "test-only-signing.pem")
	require.NoError(t, os.WriteFile(signingFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600))
	env = append(env, "CDN_LICENSE_KEYS_FILE="+keyFile)
	// M1-03：API 缺少签名私钥必须启动失败。 / Fail before listening without a signing key.
	missingCtx, missingCancel := context.WithTimeout(ctx, 10*time.Second)
	missing := licenseTestCommand(missingCtx, append(append([]string(nil), env...), "CDN_LICENSE_SIGNING_KEY_FILE="+filepath.Join(t.TempDir(), "absent.pem")), binary, "api", "--conf", configDir)
	require.Error(t, missing.Run())
	require.NoError(t, missingCtx.Err())
	missingCancel()
	env = append(env, "CDN_LICENSE_INITIAL_ADMIN_FILE="+filepath.Join(t.TempDir(), "test-only-initial-admin.txt"), "CDN_LICENSE_SIGNING_KEY_FILE="+signingFile, "CDN_LICENSE_ENV=development", "CDN_LICENSE_ALLOW_INSECURE_HTTP=true")
	_, releaseKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	releaseDER, err := x509.MarshalPKCS8PrivateKey(releaseKey)
	require.NoError(t, err)
	releaseFile := filepath.Join(t.TempDir(), "test-only-release.pem")
	require.NoError(t, os.WriteFile(releaseFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: releaseDER}), 0600))
	env = append(env, "CDN_LICENSE_RELEASE_KEY_FILE="+releaseFile, "CDN_LICENSE_RELEASE_DIR="+t.TempDir())
	env = append(env, "CDN_LICENSE_TASK_REDIS_URI="+licenseProcessQueue(t, ctx))

	process := startLicenseTestProcess(t, ctx, env, binary, "api", "--conf", configDir)
	client := &http.Client{Timeout: time.Second}
	t.Cleanup(client.CloseIdleConnections)
	url := "http://" + address
	waitLicenseHealth(t, ctx, client, process, url+"/healthz")
	// R-LIC-10：真实发布二进制忽略开发开关和伪造的 TLS 头。 / Release binary denies plaintext even with development flags.
	for _, path := range []string{"/license/client/v1/activate", "/license/client/v1/check"} {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, url+path, strings.NewReader("{}"))
		require.NoError(t, requestErr)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Forwarded-Proto", "https")
		response, responseErr := client.Do(request)
		require.NoError(t, responseErr)
		raw, readErr := io.ReadAll(response.Body)
		require.NoError(t, readErr)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusForbidden, response.StatusCode)
		require.Contains(t, string(raw), "HTTPS_REQUIRED")
	}
	for _, path := range []string{"/api/admin/v1/users", "/docs", "/docs/", "/debug", "/debug/pprof/", "/openapi.yaml"} {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, url+path, nil)
		require.NoError(t, requestErr)
		response, responseErr := client.Do(request)
		require.NoError(t, responseErr)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusNotFound, response.StatusCode, path)
	}
	var licenseConnections, masterConnections int
	require.NoError(t, licenseDB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE datname='license_process_test'),
count(*) FILTER (WHERE datname='master_process_test') FROM pg_stat_activity WHERE application_name=$1`, licenseProcessApplication).Scan(&licenseConnections, &masterConnections))
	require.Positive(t, licenseConnections, "the running license process must retain its own database connection")
	require.Zero(t, masterConnections, "the license process must not connect to the master database")
	process.stop(t)
	assertLicenseSchema(t, ctx, licenseDB, true)
	require.Equal(t, masterBefore, licenseMasterSnapshot(t, ctx, masterDB))

	// M0-08：占住门户端口仍能启动 task，且它只连接独立授权库。 / Task startup succeeds even with the portal port occupied and connects only to the license database.
	occupied, err := net.Listen("tcp", address)
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := occupied.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("close occupied portal test listener: %v", err)
		}
	})
	task := startLicenseTestProcess(t, ctx, env, binary, "task", "--conf", configDir)
	require.Eventually(t, func() bool {
		select {
		case <-task.exited:
			return false
		default:
		}
		if err := licenseDB.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE application_name=$1 AND datname='license_process_test'`, licenseProcessApplication).Scan(&licenseConnections); err != nil {
			t.Errorf("query license task connections: %v", err)
			return false
		}
		return licenseConnections > 0
	}, 10*time.Second, 100*time.Millisecond)
	task.stop(t)
	require.NoError(t, occupied.Close())
	assertLicenseSchema(t, ctx, licenseDB, true)
	require.Equal(t, masterBefore, licenseMasterSnapshot(t, ctx, masterDB))

	// M0-08：api/task 都拒绝与内嵌清单不一致的迁移历史，检查发生在监听前。 / Both modes reject incompatible migration history before opening listeners.
	for _, mode := range []string{"api", "task", "migrate", "initialize"} {
		badEnv := licenseProcessEnvironment(masterDSN, masterDSN)
		startupCtx, stopStartup := context.WithTimeout(ctx, 10*time.Second)
		command := licenseTestCommand(startupCtx, badEnv, binary, mode, "--conf", configDir)
		var output bytes.Buffer
		command.Stdout, command.Stderr = &output, &output
		err := command.Run()
		deadlineErr := startupCtx.Err()
		stopStartup()
		require.Error(t, err, mode)
		require.NoError(t, deadlineErr, "migration rejection must be immediate, not caused by process timeout")
		// 只断言预期诊断是否出现，不输出可能含连接配置的完整日志。 / Assert the expected diagnostic without printing potentially sensitive configuration logs.
		require.True(t, strings.Contains(output.String(), "migration history"), "reject incompatible migration history")
	}
	require.Equal(t, masterBefore, licenseMasterSnapshot(t, ctx, masterDB))
}

// M1-05: the real task process now requires its own disposable Redis queue.
// 任务进程连接隔离回环队列，不依赖本机已有 Redis。
func licenseProcessQueue(t *testing.T, ctx context.Context) string {
	t.Helper()
	port := network.MustParsePort("6379/tcp")
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: testcontainers.ContainerRequest{Image: "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", ExposedPorts: []string{"6379/tcp"}, Cmd: []string{"redis-server", "--save", "", "--appendonly", "no"}, HostConfigModifier: func(h *container.HostConfig) {
		h.PortBindings = network.PortMap{port: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
	}, WaitingFor: wait.ForLog("Ready to accept connections")}, Started: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
	ports, err := c.Ports(ctx)
	require.NoError(t, err)
	return "redis://" + net.JoinHostPort("127.0.0.1", ports[port][0].HostPort) + "/2"
}

// 测试仅在独立容器中创建两个数据库，所有端口只绑定回环。 / Create two databases only in a disposable container with loopback-only ports.
func licenseProcessPostgres(t *testing.T, ctx context.Context) (*sql.DB, *sql.DB, string, string) {
	t.Helper()
	setupCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	postgresPort := network.MustParsePort("5432/tcp")
	postgres, err := testcontainers.GenericContainer(setupCtx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24",
			Name:         fmt.Sprintf("cdn-go-license-process-test-%d", time.Now().UnixNano()),
			ExposedPorts: []string{"5432/tcp"},
			Tmpfs:        map[string]string{"/var/lib/postgresql/data": "rw,size=256m"},
			Env: map[string]string{
				"POSTGRES_DB":       "license_process_test",
				"POSTGRES_USER":     "test_only_user",
				"POSTGRES_PASSWORD": "Test-only-license-process-password",
			},
			HostConfigModifier: func(host *container.HostConfig) {
				host.PortBindings = network.PortMap{postgresPort: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
			},
			WaitingFor: wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
		},
		Started: true,
	})
	if postgres != nil {
		t.Cleanup(func() {
			cleanupCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
			defer stop()
			if cleanupErr := postgres.Terminate(cleanupCtx); cleanupErr != nil {
				t.Errorf("clean disposable license PostgreSQL: %v", cleanupErr)
			}
		})
	}
	require.NoError(t, err, "start disposable license PostgreSQL")
	ports, err := postgres.Ports(setupCtx)
	require.NoError(t, err)
	require.Len(t, ports[postgresPort], 1)
	require.Equal(t, "127.0.0.1", ports[postgresPort][0].HostIP.String())
	address := net.JoinHostPort("127.0.0.1", ports[postgresPort][0].HostPort)
	dsnPrefix := "postgres://test_only_user:Test-only-license-process-password@" + address + "/"
	licenseDSN := dsnPrefix + "license_process_test?sslmode=disable"
	masterDSN := dsnPrefix + "master_process_test?sslmode=disable"
	open := func(dsn string) *sql.DB {
		db, openErr := sql.Open("pgx", dsn)
		require.NoError(t, openErr)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		require.NoError(t, db.PingContext(setupCtx))
		return db
	}
	licenseDB := open(licenseDSN)
	_, err = licenseDB.ExecContext(setupCtx, "CREATE DATABASE master_process_test")
	require.NoError(t, err)
	masterDB := open(masterDSN)
	return licenseDB, masterDB, licenseDSN + "&application_name=" + licenseProcessApplication, masterDSN + "&application_name=" + licenseProcessApplication
}

func licenseMasterSnapshot(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	var snapshot string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT json_build_object(
'tables', (SELECT json_agg(tablename ORDER BY tablename) FROM pg_tables WHERE schemaname='public'),
'sentinel', (SELECT json_agg(row_to_json(s) ORDER BY id) FROM public.master_sentinel s),
'history', (SELECT json_agg(row_to_json(h) ORDER BY position) FROM public.cdn_schema_migrations h))::text`).Scan(&snapshot))
	return snapshot
}

func assertLicenseSchema(t *testing.T, ctx context.Context, db *sql.DB, bootstrapped bool) {
	t.Helper()
	var tables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename <> 'lic_schema_migrations'").Scan(&tables))
	require.Equal(t, len(entMigrate.Tables), tables)
	seedTables := map[string]bool{"lic_accounts": true, "lic_roles": true, "lic_permissions": true, "lic_apis": true, "lic_menus": true, "lic_account_roles": true, "lic_role_permissions": true, "lic_permission_apis": true, "lic_permission_menus": true, "lic_settings": true}
	for _, table := range entMigrate.Tables {
		if bootstrapped && seedTables[table.Name] {
			continue
		}
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM "`+table.Name+`"`).Scan(&count))
		require.Zero(t, count, "migrate must not seed identities; API bootstrap must not seed customer business data")
	}

}

func licenseTestAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}

func writeLicenseProcessConfig(t *testing.T, dir, dsn, address string) {
	t.Helper()
	contents := fmt.Sprintf(`server:
  rest:
    addr: %q
    timeout: 2s
data:
  database:
    driver: postgres
    source: %q
    max_idle_connections: 1
    max_open_connections: 2
  redis:
    addr: "127.0.0.1:0"
logger:
  type: std
`, address, dsn)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fixture.yaml"), []byte(contents), 0600))
}

func licenseProcessEnvironment(masterDSN, licenseDSN string) []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "CDN_") || strings.HasPrefix(name, "GWA_") || strings.HasPrefix(name, "GOWIND_") || strings.HasPrefix(name, "PG") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "CDN_MASTER_DATABASE_DSN="+masterDSN, "CDN_MASTER_REDIS_ADDR=127.0.0.1:0", "CDN_LICENSE_REDIS_ADDR=127.0.0.1:0")
	if licenseDSN != "" {
		env = append(env, "CDN_LICENSE_DATABASE_DSN="+licenseDSN)
	}
	return env
}

func licenseTestCommand(ctx context.Context, env []string, command string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	// 禁止将配置和连接凭据带入进程测试日志。 / Never expose configuration or connection credentials in process test output.
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd
}

type licenseTestProcess struct {
	cmd     *exec.Cmd
	output  bytes.Buffer
	exited  chan struct{}
	err     error
	stopped sync.Once
}

func startLicenseTestProcess(t *testing.T, ctx context.Context, env []string, command string, args ...string) *licenseTestProcess {
	t.Helper()
	process := &licenseTestProcess{cmd: licenseTestCommand(ctx, env, command, args...), exited: make(chan struct{})}
	process.cmd.Stdout, process.cmd.Stderr = &process.output, &process.output
	require.NoError(t, process.cmd.Start())
	go func() {
		process.err = process.cmd.Wait()
		close(process.exited)
	}()
	t.Cleanup(func() { process.stop(t) })
	return process
}

func (p *licenseTestProcess) stop(t *testing.T) {
	t.Helper()
	p.stopped.Do(func() {
		if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("stop license process: %v", err)
		}
		select {
		case <-p.exited:
			require.NoError(t, p.err, "license process must stop cleanly")
		case <-time.After(10 * time.Second):
			if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				t.Errorf("kill license process group: %v", err)
			}
			select {
			case <-p.exited:
			case <-time.After(5 * time.Second):
				t.Error("license process did not exit after termination")
			}
			t.Error("license process did not stop gracefully")
		}
	})
}

func waitLicenseHealth(t *testing.T, ctx context.Context, client *http.Client, process *licenseTestProcess, url string) {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		require.NoError(t, err)
		response, err := client.Do(request)
		if err == nil {
			var body struct {
				Status string `json:"status"`
			}
			decodeErr := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&body)
			require.NoError(t, response.Body.Close())
			if response.StatusCode == http.StatusOK && decodeErr == nil && body.Status == "ok" {
				return
			}
		}
		select {
		case <-process.exited:
			t.Logf("license startup diagnostic: %s", process.diagnostic())
			t.Fatalf("license process exited before health readiness: %v", process.err)
		case <-ctx.Done():
			t.Fatal("license process test timed out")
		case <-deadline.C:
			t.Fatal("license health did not become ready")
		case <-ticker.C:
		}
	}
}

// 只在失败时输出内存诊断，并替换所有测试连接串和假密码。 / Emit in-memory failure diagnostics only after redacting test connection strings and fake passwords.
func (p *licenseTestProcess) diagnostic() string {
	replacements := []string{"Test-only-license-process-password", "[redacted]", "test-only-unused-password", "[redacted]"}
	for _, entry := range p.cmd.Env {
		name, value, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(name)
		if value != "" && (strings.Contains(upper, "DSN") || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET") || strings.Contains(upper, "KEY")) {
			replacements = append(replacements, value, "[redacted]")
		}
	}
	output := strings.NewReplacer(replacements...).Replace(p.output.String())
	lines := strings.Split(output, "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	return strings.Join(lines, "\n")
}
