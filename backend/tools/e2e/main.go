// M0-07：三个门户共用隔离服务生命周期，管理端使用真实 PostgreSQL 和 Redis。 / Three portals share one isolated lifecycle; admin uses real PostgreSQL and Redis.
// 从 backend/ 构建，沿用应用固定依赖。 / Build from backend/ with the application's pinned dependencies.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	utilcrypto "github.com/tx7do/go-utils/crypto"
	"golang.org/x/crypto/bcrypt"
)

const (
	apiURL               = "http://127.0.0.1:7788"
	fakePassword         = "M0-02-E2E-only-FakePassword!"
	fakeDatabasePassword = "M0-02-E2E-only-FakeDatabasePassword"
	fakeSigningKey       = "M0-02-E2E-only-FakeSigningKey"
)

type child struct {
	name   string
	cmd    *exec.Cmd
	done   chan error
	exited chan struct{}
}

type fixture struct {
	root, temp, runID, lock, runtime string
	containers                       []string
	children                         []*child
}

type dependencies struct {
	configDir string
	dsn       string
	redis     string
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: fixture <repository-root> <helper-build-directory>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1], os.Args[2])
	if err != nil {
		fmt.Fprintf(os.Stderr, "E2E fixture: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, root, buildDir string) (err error) {
	// This directory contains only the helper executable created by start.sh.
	if err = os.RemoveAll(buildDir); err != nil {
		return fmt.Errorf("remove loaded helper executable: %w", err)
	}
	f := &fixture{root: root}
	defer func() {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			err = nil
		}
		err = errors.Join(err, f.cleanup())
	}()
	cache := filepath.Join(root, "frontend/admin/vue-vben/.cache/m0-02")
	if err = os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	lock := filepath.Join(cache, "run.lock")
	if err = os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("acquire fixture lock (another run may be active): %w", err)
	}
	f.lock = lock
	if err = os.WriteFile(filepath.Join(lock, "pid"), []byte(fmt.Sprintf("%d\n", os.Getpid())), 0600); err != nil {
		return err
	}
	runtimePath := filepath.Join(cache, "runtime.json")
	if _, err = os.Lstat(runtimePath); !errors.Is(err, os.ErrNotExist) {
		// An unknown file must not be overwritten or removed by this run.
		return errors.New("runtime.json already exists; inspect the previous fixture before retrying")
	}
	for _, port := range []string{"7788", "7789", "15666", "15667", "15668"} {
		listener, listenErr := net.Listen("tcp", "127.0.0.1:"+port)
		if listenErr != nil {
			return fmt.Errorf("E2E port %s unavailable: %w", port, listenErr)
		}
		if err = listener.Close(); err != nil {
			return err
		}
	}
	f.temp, err = os.MkdirTemp("", "cdn-go-e2e-")
	if err != nil {
		return err
	}
	var random [12]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	f.runID = hex.EncodeToString(random[:])
	apiBinary := filepath.Join(f.temp, "admin-server")
	fmt.Println("E2E: building the current backend")
	build := exec.CommandContext(ctx, "go", "build", "-o", apiBinary, "./app/admin/service/cmd/server")
	build.Dir = filepath.Join(root, "backend")
	build.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	build.Cancel = func() error { return syscall.Kill(-build.Process.Pid, syscall.SIGKILL) }
	build.WaitDelay = 8 * time.Second
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err = build.Run(); err != nil {
		return fmt.Errorf("build backend: %w", err)
	}
	backendEnv := cleanEnvironment()
	backendEnv = append(backendEnv,
		"CDN_GO_CRYPTO_KEY="+fakeSigningKey,
		"AUDIT_ARCHIVE_DIR="+filepath.Join(f.temp, "audit"))
	deps, err := f.prepareDependencies(ctx, apiBinary, backendEnv)
	if err != nil {
		return err
	}
	api, err := f.start("backend", filepath.Join(root, "backend/app/admin/service"), backendEnv, apiBinary, "-c", deps.configDir)
	if err != nil {
		return err
	}
	var captchaID string
	if err = waitFor(ctx, 90*time.Second, func() error {
		select {
		case <-api.exited:
			return errors.New("backend exited before readiness")
		default:
		}
		request, e := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/api/admin/v1/captcha", nil)
		if e != nil {
			return e
		}
		response, e := (&http.Client{Timeout: 2 * time.Second}).Do(request)
		if e != nil {
			return e
		}
		defer func() {
			if closeErr := response.Body.Close(); closeErr != nil {
				fmt.Fprintf(os.Stderr, "close readiness response: %v\n", closeErr)
			}
		}()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("captcha readiness HTTP %d", response.StatusCode)
		}
		var body struct {
			CaptchaID string `json:"captchaId"`
		}
		if e = json.NewDecoder(response.Body).Decode(&body); e != nil {
			return e
		}
		if body.CaptchaID == "" {
			return errors.New("captcha readiness returned an empty ID")
		}
		captchaID = body.CaptchaID
		return nil
	}); err != nil {
		return fmt.Errorf("backend readiness: %w", err)
	}
	if err = replaceFixturePassword(ctx, deps.dsn); err != nil {
		return err
	}
	key, err := output(ctx, "docker", "exec", deps.redis, "redis-cli", "--scan", "--pattern", "*:captcha:"+captchaID)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(key, ":"+captchaID) || strings.Contains(key, "\n") {
		return errors.New("cannot determine the running backend's captcha prefix")
	}
	runtime, err := json.Marshal(map[string]string{
		"redisContainer": deps.redis, "captchaPrefix": strings.TrimSuffix(key, captchaID),
		"username": "admin", "password": fakePassword, "apiURL": apiURL,
	})
	if err != nil {
		return err
	}
	file, err := os.OpenFile(runtimePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	f.runtime = runtimePath
	_, writeErr := file.Write(runtime)
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	frontendEnv := append(cleanEnvironment(),
		"VITE_GLOB_API_URL="+apiURL, "VITE_GLOB_SSE_URL=http://127.0.0.1:7789/events",
		"VITE_AES_KEY="+string(utilcrypto.DefaultAESKey))
	// 两个桩门户先就绪，最后开放 Playwright 等待的管理端。 / Start stub portals before exposing the admin readiness URL to Playwright.
	for _, app := range []struct{ name, port string }{{"user", "15667"}, {"license", "15668"}} {
		vite, startErr := f.start("Vite "+app.name, filepath.Join(root, "frontend/admin/vue-vben/apps", app.name), cleanEnvironment(),
			"pnpm", "exec", "vite", "--host", "127.0.0.1", "--port", app.port, "--strictPort", "--mode", "e2e")
		if startErr != nil {
			return startErr
		}
		if err = waitFrontend(ctx, vite, "http://127.0.0.1:"+app.port+"/"); err != nil {
			return fmt.Errorf("%s frontend readiness: %w", app.name, err)
		}
	}
	_, err = f.start("Vite admin", filepath.Join(root, "frontend/admin/vue-vben/apps/admin"), frontendEnv,
		"pnpm", "exec", "vite", "--host", "127.0.0.1", "--port", "15666", "--strictPort", "--mode", "development")
	if err != nil {
		return err
	}
	fmt.Println("E2E: API, user and license ready; starting admin at http://127.0.0.1:15666/admin/")
	return waitChildren(ctx, f.children)
}

// 等待任一托管进程退出，错误传播后由统一清理回收全部资源。 / Propagate any managed process exit before shared cleanup reclaims every resource.
func waitChildren(ctx context.Context, children []*child) error {
	stopped := make(chan error, len(children))
	for _, process := range children {
		go func() {
			select {
			case <-ctx.Done():
			case err := <-process.done:
				stopped <- fmt.Errorf("%s stopped unexpectedly: %w", process.name, err)
			}
		}()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-stopped:
		return err
	}
}

// 仅探测本地前端，进程退出或超时立即失败。 / Probe local frontend readiness and fail on exit or timeout.
func waitFrontend(ctx context.Context, process *child, url string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err == nil {
			if closeErr := response.Body.Close(); closeErr != nil {
				return closeErr
			}
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-process.exited:
			return errors.New("frontend exited before readiness")
		case <-ticker.C:
		}
	}
}

// M0-05：先完成显式迁移，再启动 Redis 和应用。 / Migrate before starting Redis or the application.
func (f *fixture) prepareDependencies(ctx context.Context, apiBinary string, backendEnv []string) (dependencies, error) {
	fmt.Println("E2E: starting isolated PostgreSQL 17")
	postgres, err := f.container(ctx, "postgres", "5432", "postgres:17-alpine",
		[]string{"--tmpfs", "/var/lib/postgresql/data:rw,size=512m", "-e", "POSTGRES_DB=cdn_go_e2e", "-e", "POSTGRES_USER=e2e", "-e", "POSTGRES_PASSWORD=" + fakeDatabasePassword}, nil)
	if err != nil {
		return dependencies{}, err
	}
	if err = waitFor(ctx, time.Minute, func() error {
		_, e := output(ctx, "docker", "exec", postgres, "pg_isready", "-U", "e2e", "-d", "cdn_go_e2e")
		return e
	}); err != nil {
		return dependencies{}, fmt.Errorf("PostgreSQL readiness: %w", err)
	}
	pgAddress, err := publishedAddress(ctx, postgres, "5432")
	if err != nil {
		return dependencies{}, err
	}
	deps := dependencies{
		configDir: filepath.Join(f.temp, "configs"),
		dsn:       "postgres://e2e:" + fakeDatabasePassword + "@" + pgAddress + "/cdn_go_e2e?sslmode=disable",
	}
	// Redis 尚未创建；端口 0 不能提供 Redis 服务。 / Redis does not exist yet, and port zero cannot serve Redis.
	if err = f.writeConfig(deps.configDir, deps.dsn, "127.0.0.1:0"); err != nil {
		return dependencies{}, err
	}
	fmt.Println("E2E: applying embedded migrations without Redis")
	if err = f.migrate(ctx, apiBinary, deps.configDir, backendEnv); err != nil {
		return dependencies{}, err
	}
	fmt.Println("E2E: migrations complete; starting isolated Redis 7.2")
	deps.redis, err = f.container(ctx, "redis", "6379", "redis:7.2-alpine", nil, []string{"redis-server", "--save", "", "--appendonly", "no"})
	if err != nil {
		return dependencies{}, err
	}
	if err = waitFor(ctx, time.Minute, func() error {
		value, e := output(ctx, "docker", "exec", deps.redis, "redis-cli", "PING")
		if e != nil {
			return e
		}
		if value != "PONG" {
			return errors.New("redis did not answer PONG")
		}
		return nil
	}); err != nil {
		return dependencies{}, fmt.Errorf("redis readiness: %w", err)
	}
	redisAddress, err := publishedAddress(ctx, deps.redis, "6379")
	if err != nil {
		return dependencies{}, err
	}
	if err = f.writeConfig(deps.configDir, deps.dsn, redisAddress); err != nil {
		return dependencies{}, err
	}
	return deps, nil
}

func (f *fixture) migrate(ctx context.Context, apiBinary, configDir string, backendEnv []string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, apiBinary, "migrate", "--conf", configDir)
	cmd.Dir, cmd.Env = filepath.Join(f.root, "backend/app/admin/service"), backendEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 8 * time.Second
	// 迁移错误可能包含连接凭据，只报告退出状态。 / Migration output may contain credentials; report only the exit status.
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("migrate temporary database: %w", errors.Join(err, ctx.Err()))
	}
	return nil
}

func replaceFixturePassword(ctx context.Context, dsn string) (err error) {
	connection, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect temporary database: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = errors.Join(err, connection.Close(closeCtx))
	}()
	hash, err := bcrypt.GenerateFromPassword([]byte(fakePassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	result, err := connection.Exec(ctx, `UPDATE sys_user_credentials SET credential=$1
		WHERE identifier=$2 AND tenant_id=0 AND identity_type='USERNAME' AND credential_type='PASSWORD_HASH'`, string(hash), "admin")
	if err != nil {
		return fmt.Errorf("set fixture administrator password: %w", err)
	}
	if result.RowsAffected() != 1 {
		return fmt.Errorf("expected one seeded administrator credential; updated %d", result.RowsAffected())
	}
	return nil
}

func (f *fixture) writeConfig(dir, dsn, redisAddress string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	storage := filepath.Join(f.temp, "files")
	if err := os.MkdirAll(storage, 0700); err != nil {
		return err
	}
	config := fmt.Sprintf(`server:
  rest:
    addr: "127.0.0.1:7788"
    timeout: 10s
    cors:
      allow_credentials: true
      origins: ["http://127.0.0.1:15666"]
      methods: ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"]
      headers: ["X-Requested-With", "X-Request-ID", "Content-Type", "Authorization", "Idempotency-Key", "X-Captcha-Id", "X-Captcha-Value"]
    middleware:
      enable_logging: false
      enable_recovery: true
      enable_validate: true
      enable_metadata: true
  sse:
    addr: "127.0.0.1:7789"
    codec: json
    path: /events
    auto_stream: true
    auto_reply: false
  asynq:
    uri: "redis://%s/1"
    codec: json
    concurrency: 2
    shutdown_timeout: 5s
    enable_gracefully_shutdown: true
    location: Asia/Shanghai
    queues: {critical: 10, default: 5, low: 1}
data:
  database:
    driver: postgres
    source: %q
    debug: false
    enable_trace: false
    enable_metrics: false
    max_idle_connections: 5
    max_open_connections: 10
    connection_max_lifetime: 300s
  redis:
    addr: %q
    dial_timeout: 10s
    read_timeout: 2s
    write_timeout: 2s
authn:
  type: jwt
  jwt:
    method: HS256
    key: %q
    access_token_expires: 5400s
    refresh_token_expires: 43200s
authz:
  type: casbin
logger:
  type: std
storage:
  root_dir: %q
`, redisAddress, dsn, redisAddress, fakeSigningKey, storage)
	return os.WriteFile(filepath.Join(dir, "fixture.yaml"), []byte(config), 0600)
}

func cleanEnvironment() []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "VITE_") || strings.HasPrefix(name, "GWA_") || strings.HasPrefix(name, "GOWIND_") || strings.HasPrefix(name, "CDN_") || strings.HasPrefix(name, "AUDIT_") {
			continue
		}
		env = append(env, entry)
	}
	return env
}

func output(ctx context.Context, command string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, command, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	value, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", command, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(value)), nil
}

func (f *fixture) container(ctx context.Context, kind, port, image string, options, command []string) (string, error) {
	name := "cdn-go-e2e-" + f.runID + "-" + kind
	// Record before creation: even interruption of docker create is cleaned up.
	f.containers = append(f.containers, name)
	args := []string{"create", "--name", name, "--label", "cdn-go.e2e.run=" + f.runID, "-p", "127.0.0.1::" + port}
	args = append(args, options...)
	args = append(args, image)
	args = append(args, command...)
	if _, err := output(ctx, "docker", args...); err != nil {
		return "", err
	}
	if _, err := output(ctx, "docker", "start", name); err != nil {
		return "", err
	}
	return name, nil
}

func publishedAddress(ctx context.Context, container, port string) (string, error) {
	address, err := output(ctx, "docker", "port", container, port+"/tcp")
	if err != nil {
		return "", err
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return "", fmt.Errorf("unexpected fixture port binding %q", address)
	}
	return address, nil
}

func waitFor(ctx context.Context, timeout time.Duration, probe func() error) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	var last error
	for {
		if last = probe(); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("timed out: %w", last)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (f *fixture) start(name, dir string, env []string, command string, args ...string) (*child, error) {
	cmd := exec.Command(command, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	reader, writer := io.Pipe()
	cmd.Stdout, cmd.Stderr = writer, writer
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, reader.Close(), writer.Close())
	}
	p := &child{name: name, cmd: cmd, done: make(chan error, 1), exited: make(chan struct{})}
	f.children = append(f.children, p)
	go func() {
		err := cmd.Wait()
		if err == nil {
			err = errors.New("process exited with status 0")
		}
		if closeErr := writer.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		p.done <- err
		close(p.exited)
	}()
	go func() {
		defer func() {
			if err := reader.Close(); err != nil {
				fmt.Fprintf(os.Stderr, "close %s output: %v\n", name, err)
			}
		}()
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		// Never send sensitive request, auth, or SQL credential data to test logs.
		for scanner.Scan() {
			line := scanner.Text()
			lower := strings.ToLower(line)
			sensitive := false
			for _, word := range []string{"password", "credential", "token", "captcha", "authorization", "secret", "private_key", "signingkey"} {
				if strings.Contains(lower, word) {
					sensitive = true
					break
				}
			}
			if !sensitive {
				fmt.Fprintf(os.Stderr, "[%s] %s\n", name, line)
			}
		}
		if err := scanner.Err(); err != nil {
			fmt.Fprintf(os.Stderr, "read %s output: %v\n", name, err)
		}
	}()
	return p, nil
}

func (f *fixture) cleanup() error {
	var errs []error
	var wait sync.WaitGroup
	for _, p := range f.children {
		wait.Add(1)
		go func(p *child) {
			defer wait.Done()
			if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
				fmt.Fprintf(os.Stderr, "stop %s: %v\n", p.name, err)
			}
			select {
			case <-p.exited:
			case <-time.After(8 * time.Second):
			}
			// Descendants may outlive their original process; terminate the group.
			if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				fmt.Fprintf(os.Stderr, "kill %s group: %v\n", p.name, err)
			}
		}(p)
	}
	wait.Wait()
	for _, name := range f.containers {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		label, err := output(ctx, "docker", "inspect", "--format", `{{index .Config.Labels "cdn-go.e2e.run"}}`, name)
		if err == nil && label == f.runID {
			if _, err = output(ctx, "docker", "rm", "-f", "-v", name); err != nil {
				errs = append(errs, err)
			}
		} else if err != nil && !strings.Contains(err.Error(), "No such") {
			errs = append(errs, err)
		}
		cancel()
	}
	for _, path := range []string{f.runtime, f.temp, f.lock} {
		if path != "" {
			if err := os.RemoveAll(path); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
