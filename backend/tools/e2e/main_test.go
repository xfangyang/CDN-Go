package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// M0-07：任一门户退出都结束夹具，不能只监督管理端。 / Any portal exit must stop the fixture, not only the admin portal.
func TestM007AnyPortalExitStopsFixture(t *testing.T) {
	for _, name := range []string{"Vite admin", "Vite user", "Vite license"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var children []*child
			want := errors.New("test-only frontend exit")
			for _, portal := range []string{"Vite admin", "Vite user", "Vite license"} {
				process := &child{name: portal, done: make(chan error, 1)}
				if portal == name {
					process.done <- want
				}
				children = append(children, process)
			}
			err := waitChildren(ctx, children)
			if !errors.Is(err, want) || !strings.Contains(err.Error(), name) {
				t.Fatalf("unexpected process failure: %v", err)
			}
		})
	}
}

// M0-07：门户须返回成功状态，提前退出不能视为就绪。 / A portal must respond successfully; early exit is not readiness.
func TestM007FrontendReadiness(t *testing.T) {
	for _, ready := range []bool{false, true} {
		t.Run(fmt.Sprint(ready), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if !ready {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			}))
			defer server.Close()
			process := &child{exited: make(chan struct{})}
			if !ready {
				close(process.exited)
			}
			err := waitFrontend(t.Context(), process, server.URL)
			if (err == nil) != ready {
				t.Fatalf("readiness mismatch: %v", err)
			}
		})
	}
}

// M0-08：运行目录只能包含复制的可执行文件，不携带外部前端资源。 / The runtime copy contains only the executable, without external frontend resources.
func TestM008CopyDeliveryBinary(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "delivery")
	destination := filepath.Join(dir, "run", "cdn-master")
	if err := os.Mkdir(filepath.Dir(destination), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("M0-08 fake executable"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := copyBinary(source, destination); err != nil {
		t.Fatal(err)
	}
	if got := readFixtureFile(t, destination); got != "M0-08 fake executable" {
		t.Fatal("binary copy changed contents")
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatal("binary copy must be private and executable")
	}
	if err = copyBinary(source, destination); !errors.Is(err, os.ErrExist) {
		t.Fatal("binary copy must not overwrite an existing runtime file")
	}
}

// M0-08：任务模式与授权中心使用各自声明的监听地址，供浏览器验证没有监听。 / Task and license configurations declare separate addresses for negative listener checks.
func TestM008TaskAndLicenseConfiguration(t *testing.T) {
	f := &fixture{temp: t.TempDir()}
	dir := filepath.Join(f.temp, "master-task")
	if err := f.writeMasterConfig(dir, "fake-e2e-dsn", "127.0.0.1:16379", "127.0.0.1:7791", "127.0.0.1:7792"); err != nil {
		t.Fatal(err)
	}
	config := readFixtureFile(t, filepath.Join(dir, "fixture.yaml"))
	for _, address := range []string{"127.0.0.1:7791", "127.0.0.1:7792"} {
		if !strings.Contains(config, address) {
			t.Fatalf("missing task address %s", address)
		}
	}
	dir = filepath.Join(f.temp, "license-task")
	if err := writeLicenseConfig(dir, "fake-e2e-license-dsn", "127.0.0.1:7793"); err != nil {
		t.Fatal(err)
	}
	config = readFixtureFile(t, filepath.Join(dir, "fixture.yaml"))
	if !strings.Contains(config, "fake-e2e-license-dsn") || !strings.Contains(config, "127.0.0.1:7793") {
		t.Fatal("license fixture configuration lost its isolated settings")
	}
}

// M0-05：迁移失败阻止 Redis 和应用启动。 / Failed migration blocks Redis and application startup.
func TestM005MigrationFailureStopsDependencies(t *testing.T) {
	f, binary, eventsPath := fakeDependencyCommands(t, "23")
	_, err := f.prepareDependencies(t.Context(), binary, os.Environ())
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
		t.Fatalf("expected migration exit status 23, got %v", err)
	}
	if strings.Contains(err.Error(), "fake-e2e-private-output") {
		t.Fatal("migration output leaked into the reported error")
	}
	events := readFixtureFile(t, eventsPath)
	if !strings.Contains(events, "migrate\n") || strings.Contains(events, "-redis") {
		t.Fatalf("unexpected dependency sequence: %s", events)
	}
	if len(f.containers) != 1 || !strings.HasSuffix(f.containers[0], "-postgres") || len(f.children) != 0 {
		t.Fatal("migration failure left unexpected services to clean up")
	}
	assertMigrationConfig(t)
}

// M0-05：迁移时无 Redis，成功后写入实际 Redis 地址。 / Migration runs without Redis, then the runtime configuration receives its address.
func TestM005MigrationPrecedesRedis(t *testing.T) {
	f, binary, eventsPath := fakeDependencyCommands(t, "0")
	deps, err := f.prepareDependencies(t.Context(), binary, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	assertMigrationConfig(t)
	events := readFixtureFile(t, eventsPath)
	migrationIndex := strings.Index(events, "migrate\n")
	redisIndex := strings.Index(events, "create:cdn-go-e2e-unit-test-redis\n")
	if migrationIndex < 0 || redisIndex < migrationIndex {
		t.Fatalf("unexpected dependency sequence: %s", events)
	}
	configPath := filepath.Join(deps.configDir, "fixture.yaml")
	config := readFixtureFile(t, configPath)
	if !strings.Contains(config, `addr: "127.0.0.1:16379"`) || strings.Contains(config, "127.0.0.1:0") {
		t.Fatal("runtime configuration did not replace the unavailable Redis address")
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("runtime configuration is not private")
	}
	if deps.redis != "cdn-go-e2e-unit-test-redis" || len(f.containers) != 2 {
		t.Fatal("expected PostgreSQL and Redis to be registered for cleanup")
	}
}

// M0-05：取消迁移保留上下文错误且不启动命令。 / Cancellation preserves the context error without starting the command.
func TestM005MigrationCancellation(t *testing.T) {
	f, binary, eventsPath := fakeDependencyCommands(t, "0")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := f.migrate(ctx, binary, filepath.Join(f.temp, "configs"), os.Environ())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled migration, got %v", err)
	}
	if _, err = os.Stat(eventsPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("canceled migration unexpectedly started a command")
	}
}

// M0-05：宿主数据库环境不能覆盖隔离夹具。 / Host database overrides must not escape fixture isolation.
func TestM005CleanEnvironmentRemovesDatabaseOverrides(t *testing.T) {
	t.Setenv("CDN_MASTER_DATABASE_DSN", "fake-e2e-host-database")
	t.Setenv("CDN_MASTER_REDIS_ADDR", "fake-e2e-host-redis")
	t.Setenv("CDN_MASTER_REDIS_PASSWORD", "fake-e2e-host-password")
	for _, entry := range cleanEnvironment() {
		if strings.HasPrefix(entry, "CDN_MASTER_") {
			t.Fatal("host application configuration leaked into the fixture environment")
		}
	}
}

func assertMigrationConfig(t *testing.T) {
	t.Helper()
	config := readFixtureFile(t, os.Getenv("E2E_MIGRATION_CONFIG"))
	if !strings.Contains(config, `addr: "127.0.0.1:0"`) || !strings.Contains(config, `uri: "redis://127.0.0.1:0/1"`) {
		t.Fatal("migration configuration must have unavailable Redis endpoints")
	}
	if strings.Contains(config, "migrate:") {
		t.Fatal("fixture must not enable automatic schema migration")
	}
}

func readFixtureFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

// 只模拟子进程协议，不启动 Docker 或数据库。 / Simulate subprocess protocols without running Docker or a database.
func fakeDependencyCommands(t *testing.T, migrationExit string) (*fixture, string, string) {
	t.Helper()
	dir := t.TempDir()
	serviceDir := filepath.Join(dir, "backend/app/admin/service")
	if err := os.MkdirAll(serviceDir, 0700); err != nil {
		t.Fatal(err)
	}
	commands := filepath.Join(dir, "commands")
	if err := os.Mkdir(commands, 0700); err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(dir, "events")
	t.Setenv("PATH", commands+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("E2E_EVENTS", events)
	t.Setenv("E2E_MIGRATION_CONFIG", filepath.Join(dir, "migration.yaml"))
	t.Setenv("E2E_MIGRATION_EXIT", migrationExit)
	docker := `#!/bin/sh
set -eu
case "$1" in
  create) printf 'create:%s\n' "$3" >> "$E2E_EVENTS" ;;
  start) printf 'start:%s\n' "$2" >> "$E2E_EVENTS" ;;
  exec)
    case "$3" in
      pg_isready) exit 0 ;;
      redis-cli) printf 'PONG\n' ;;
      *) exit 98 ;;
    esac
    ;;
  port)
    case "$2" in
      *-postgres) printf '127.0.0.1:15432\n' ;;
      *-redis) printf '127.0.0.1:16379\n' ;;
      *) exit 98 ;;
    esac
    ;;
  *) exit 98 ;;
esac
`
	backend := `#!/bin/sh
set -eu
[ "$#" -eq 3 ] && [ "$1" = migrate ] && [ "$2" = --conf ] || exit 99
printf 'migrate\n' >> "$E2E_EVENTS"
cp "$3/fixture.yaml" "$E2E_MIGRATION_CONFIG"
printf 'fake-e2e-private-output\n' >&2
exit "$E2E_MIGRATION_EXIT"
`
	binary := filepath.Join(commands, "admin-server")
	for path, contents := range map[string]string{filepath.Join(commands, "docker"): docker, binary: backend} {
		if err := os.WriteFile(path, []byte(contents), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return &fixture{root: dir, temp: dir, runID: "unit-test"}, binary, events
}
