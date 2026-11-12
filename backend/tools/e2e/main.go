// M0-08：内嵌生产门户和开发测试门户共用隔离服务生命周期。 / Embedded production and development test portals share one isolated lifecycle.
// 从 backend/ 构建，沿用应用固定依赖。 / Build from backend/ with the application's pinned dependencies.
package main

import (
	"bufio"
	"bytes"
	"cdn-go/internal/testsmtp"
	"cdn-go/internal/testtls"
	keycrypto "cdn-go/pkg/crypto"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	utilcrypto "github.com/tx7do/go-utils/crypto"
)

const (
	apiURL               = "https://localhost:7788"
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
	masterTLS                                  testtls.Material
	masterRedirectURL, masterCommunicationURL  string
	masterDomainAdminURL, masterDomainUserURL  string
	licenseDSN                                 string
	masterLicenseKey                           ed25519.PrivateKey
	masterSecrets                              *keycrypto.Keyring
	licenseRoots                               *x509.CertPool
	masterActivationCode                       string
	root, temp, runID, lock, runtime           string
	binaryDir                                  string
	databaseName, licenseCenter, jwtSigningKey string
	browserDependencies                        *browserDependencyRuntime
	dependencyFixtures                         []*fixture
	masterInitialFile                          string
	containers                                 []string
	preserveDatabases                          bool
	reviewServices                             map[string]reviewService
	children                                   []*child
	smtp                                       *testsmtp.Server
}

type dependencies struct {
	configDir string
	dsn       string
	redis     string
	redisAddr string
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
	if _, err := browserSuites(os.Getenv("CDN_E2E_BROWSER_SUITES")); err != nil {
		return err
	}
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
	for _, port := range []string{"7788", "7789", "7790", "7791", "7792", "7793", "15666", "15667", "15668"} {
		listener, listenErr := net.Listen("tcp", "127.0.0.1:"+port)
		if listenErr != nil {
			return fmt.Errorf("E2E port %s unavailable: %w", port, listenErr)
		}
		if err = listener.Close(); err != nil {
			return err
		}
	}
	stateParent := os.Getenv("CDN_E2E_PRESERVE_DATABASES_DIR")
	if stateParent != "" {
		if !filepath.IsAbs(stateParent) {
			return fmt.Errorf("CDN_E2E_PRESERVE_DATABASES_DIR must be absolute")
		}
		if err = os.MkdirAll(stateParent, 0700); err != nil {
			return err
		}
		f.preserveDatabases = true
	}
	f.temp, err = os.MkdirTemp(stateParent, "cdn-go-e2e-")
	if err != nil {
		return err
	}
	f.temp, err = filepath.EvalSymlinks(f.temp)
	if err != nil {
		return err
	}
	var random [12]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	f.runID = hex.EncodeToString(random[:])
	if err = f.prepareBinaries(ctx); err != nil {
		return err
	}
	apiBinary := filepath.Join(f.binaryDir, "cdn-master")
	backendEnv := cleanEnvironment()
	backendEnv = append(backendEnv,
		"CDN_GO_CRYPTO_KEY="+fakeSigningKey,
		"AUDIT_ARCHIVE_DIR="+filepath.Join(f.temp, "audit"))
	backendEnv, err = f.prepareMasterAuth(backendEnv)
	if err != nil {
		return err
	}
	deps, err := f.prepareDependencies(ctx, apiBinary, backendEnv)
	if err != nil {
		return err
	}
	api, err := f.start("master api", f.binaryDir, backendEnv, apiBinary, "api", "--conf", deps.configDir)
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
		response, e := f.masterHTTPClient(2 * time.Second).Do(request)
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
	if err = f.bootstrapMasterPassword(ctx, apiURL, deps.redisAddr); err != nil {
		return err
	}
	if err = f.seedMasterLicense(ctx, deps.dsn); err != nil {
		return err
	}
	if err = seedMasterBrowserAccounts(ctx, deps.dsn, f.masterSecrets); err != nil {
		return err
	}
	if err = seedM301NodeInventory(ctx, deps.dsn); err != nil {
		return err
	}
	if err = f.seedM303Node(ctx, deps.dsn); err != nil {
		return err
	}
	if err = f.seedM307Node(ctx, deps.dsn); err != nil {
		return err
	}
	if err = f.seedM308Node(ctx, deps.dsn); err != nil {
		return err
	}
	if err = f.startProductionProcesses(ctx, deps, backendEnv); err != nil {
		return err
	}
	if err = f.prepareBrowserDependencies(ctx); err != nil {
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
		"userCaptchaPrefix": strings.TrimSuffix(strings.TrimSuffix(key, captchaID), ":captcha:") + ":user:captcha:",
		"username":          "admin", "password": fakePassword, "apiURL": apiURL,
		"sseURL": apiURL + "/events", "licenseURL": "https://127.0.0.1:7790/",
		"masterActivationCode":   f.masterActivationCode,
		"postgresContainer":      f.containers[0],
		"binaryDirectory":        f.binaryDir,
		"sellerInitialFile":      filepath.Join(f.temp, "license-test-only-initial.txt"),
		"smtpFile":               filepath.Join(f.temp, "test-only-mails.json"),
		"masterSMTPAddress":      f.smtp.Addr(),
		"masterTLSURL":           "https://localhost:7794/",
		"masterCAFile":           filepath.Join(f.temp, "test-only-browser-ca.pem"),
		"masterHTTPURL":          f.masterRedirectURL,
		"masterCommunicationURL": f.masterCommunicationURL,
		"masterDomainAdminURL":   f.masterDomainAdminURL,
		"masterDomainUserURL":    f.masterDomainUserURL,
		"runId":                  f.runID,
		"scopedMonitorRuntime":   f.browserDependencies.ScopedMonitorRuntime,
		"dnsRuntime":             f.browserDependencies.DNSRuntime,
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
		"VITE_GLOB_API_URL=/", "VITE_GLOB_SSE_URL=/events", "CDN_E2E_MASTER_API="+apiURL, "NODE_EXTRA_CA_CERTS="+f.masterTLS.CAFile,
		"VITE_AES_KEY="+string(utilcrypto.DefaultAESKey))
	// 两个桩门户先就绪，最后开放 Playwright 等待的管理端。 / Start stub portals before exposing the admin readiness URL to Playwright.
	for _, app := range []struct{ name, port string }{{"user", "15667"}, {"license", "15668"}} {
		vite, startErr := f.start("Vite "+app.name, filepath.Join(root, "frontend/admin/vue-vben/apps", app.name), frontendEnv,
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
	fmt.Println("E2E: embedded portals and isolated workers ready; starting development admin at http://127.0.0.1:15666/admin/")
	return waitChildren(ctx, f.children)
}

// M0-08：只将内嵌资源的程序复制到空运行目录，不复制任何前端文件。 / Copy only programs with embedded assets into an empty working directory, without frontend files.
func (f *fixture) prepareBinaries(ctx context.Context) error {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f.masterLicenseKey = key
	fmt.Println("E2E: building Linux amd64 delivery binaries with embedded production portals")
	if err := f.buildCommand(ctx, "make", "build"); err != nil {
		return err
	}
	sourceDir := filepath.Join(f.root, "dist")
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		fmt.Printf("E2E: building native %s/%s development regression binaries; Linux deliverables remain in dist\n", runtime.GOOS, runtime.GOARCH)
		if err := f.buildCommand(ctx, "sh", filepath.Join(f.root, "scripts/build.sh"), "--native"); err != nil {
			return err
		}
		sourceDir = filepath.Join(sourceDir, "native")
	}
	f.binaryDir = filepath.Join(f.temp, "run")
	if err := os.Mkdir(f.binaryDir, 0700); err != nil {
		return err
	}
	for _, name := range []string{"cdn-master", "cdn-license"} {
		if err := copyBinary(filepath.Join(sourceDir, name), filepath.Join(f.binaryDir, name)); err != nil {
			return err
		}
	}
	return nil
}

func (f *fixture) buildCommand(ctx context.Context, command string, args ...string) error {
	build := exec.CommandContext(ctx, command, args...)
	build.Dir, build.Env = f.root, append(cleanEnvironment(), "CDN_LICENSE_VERIFY_KEY="+base64.RawURLEncoding.EncodeToString(f.masterLicenseKey.Public().(ed25519.PublicKey)))
	build.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	build.Cancel = func() error { return syscall.Kill(-build.Process.Pid, syscall.SIGKILL) }
	build.WaitDelay = 8 * time.Second
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("build embedded binaries: %w", err)
	}
	return nil
}

func copyBinary(source, destination string) (err error) {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	return errors.Join(copyErr, output.Close())
}

// M0-08：授权中心独立数据库；两种任务进程均没有门户监听。 / License uses a separate database; neither task process serves a portal.
func (f *fixture) startProductionProcesses(ctx context.Context, deps dependencies, env []string) error {
	licenseDSN, err := createLicenseDatabase(ctx, deps.dsn)
	f.licenseDSN = licenseDSN
	if err != nil {
		return err
	}
	licenseConfig := filepath.Join(f.temp, "license-configs")
	licenseTLSDir := filepath.Join(f.temp, "license-tls")
	roots := f.licenseRoots
	if err != nil {
		return err
	}
	if err = writeLicenseConfig(licenseConfig, licenseDSN, "127.0.0.1:7790", licenseTLSDir); err != nil {
		return err
	}
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return err
	}
	keyJSON, err := json.Marshal(map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}})
	if err != nil {
		return err
	}
	keyFile := filepath.Join(f.temp, "license-test-only-keys.json")
	if err = os.WriteFile(keyFile, keyJSON, 0600); err != nil {
		return err
	}
	signingKey := f.masterLicenseKey
	der, err := x509.MarshalPKCS8PrivateKey(signingKey)
	if err != nil {
		return err
	}
	signingFile := filepath.Join(f.temp, "license-test-only-signing.pem")
	if err = os.WriteFile(signingFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		return err
	}
	releaseSeed := sha256.Sum256([]byte("TEST ONLY M1-07 browser release signing"))
	releaseDER, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(releaseSeed[:]))
	if err != nil {
		return err
	}
	releaseFile := filepath.Join(f.temp, "license-test-only-release.pem")
	if err = os.WriteFile(releaseFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: releaseDER}), 0600); err != nil {
		return err
	}
	licenseEnv := append(append([]string(nil), env...), "CDN_LICENSE_KEYS_FILE="+keyFile, "CDN_LICENSE_SIGNING_KEY_FILE="+signingFile, "CDN_LICENSE_REDIS_ADDR="+deps.redisAddr, "CDN_LICENSE_INITIAL_ADMIN_FILE="+filepath.Join(f.temp, "license-test-only-initial.txt"), "CDN_LICENSE_TASK_REDIS_URI=redis://"+deps.redisAddr+"/2", "CDN_LICENSE_TRUSTED_PROXIES=127.0.0.1/32")
	licenseEnv = append(licenseEnv, "CDN_LICENSE_RELEASE_KEY_FILE="+releaseFile, "CDN_LICENSE_RELEASE_DIR="+filepath.Join(f.temp, "test-only-releases"))
	licenseBinary := filepath.Join(f.binaryDir, "cdn-license")
	if err = f.migrate(ctx, licenseBinary, licenseConfig, env); err != nil {
		return err
	}
	license, err := f.start("license api", f.binaryDir, licenseEnv, licenseBinary, "api", "--conf", licenseConfig)
	if err != nil {
		return err
	}
	if err = waitFrontend(ctx, license, "https://127.0.0.1:7790/healthz", roots); err != nil {
		return fmt.Errorf("license readiness: %w", err)
	}
	if err = seedLicenseBrowserSellers(ctx, licenseDSN, key); err != nil {
		return err
	}
	var messages []testsmtp.Message
	var mailMu sync.Mutex
	f.smtp, err = testsmtp.New(func(message testsmtp.Message) error {
		mailMu.Lock()
		defer mailMu.Unlock()
		messages = append(messages, message)
		raw, err := json.Marshal(messages)
		if err != nil {
			return err
		}
		path := filepath.Join(f.temp, "test-only-mails.json")
		if err = os.WriteFile(path+".tmp", raw, 0600); err != nil {
			return err
		}
		return os.Rename(path+".tmp", path)
	})
	if err != nil {
		return err
	}
	if err = seedLicenseBrowserStore(ctx, licenseDSN, f.smtp.Addr()); err != nil {
		return err
	}
	if err = f.activateMasterFixture(ctx, deps.dsn, licenseDSN); err != nil {
		return err
	}
	masterTLSConfig := filepath.Join(f.temp, "master-tls-configs")
	masterRoots := f.masterTLS.Roots
	if err = f.writeMasterConfig(masterTLSConfig, deps.dsn, deps.redisAddr, "127.0.0.1:7794", "127.0.0.1:7795"); err != nil {
		return err
	}
	masterHTTPS, err := f.start("master HTTPS api", f.binaryDir, env, filepath.Join(f.binaryDir, "cdn-master"), "api", "--conf", masterTLSConfig)
	if err != nil {
		return err
	}
	if err = waitFrontend(ctx, masterHTTPS, "https://localhost:7794/api/admin/v1/captcha", masterRoots); err != nil {
		return err
	}
	// Exercise real distinct .test portal hosts in Chromium, with loopback-only DNS mapping.
	domainAddress, err := unusedFixtureAddress()
	if err != nil {
		return err
	}
	domainConfig := filepath.Join(f.temp, "master-domain-configs")
	if err = f.writeMasterConfig(domainConfig, deps.dsn, deps.redisAddr, domainAddress, "127.0.0.1:0", "admin.cdn.test", "user.cdn.test"); err != nil {
		return err
	}
	_, domainPort, err := net.SplitHostPort(domainAddress)
	if err != nil {
		return err
	}
	f.masterDomainAdminURL, f.masterDomainUserURL = "https://admin.cdn.test:"+domainPort, "https://user.cdn.test:"+domainPort
	domains, err := f.start("master domain API", f.binaryDir, env, filepath.Join(f.binaryDir, "cdn-master"), "api", "--conf", domainConfig)
	if err != nil {
		return err
	}
	domainClient := f.masterHTTPClient(2 * time.Second)
	defer domainClient.CloseIdleConnections()
	domainClient.Transport.(*http.Transport).TLSClientConfig.ServerName = "admin.cdn.test"
	if err = waitFor(ctx, 30*time.Second, func() error {
		select {
		case <-domains.exited:
			return fmt.Errorf("domain API exited before readiness")
		default:
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://localhost:"+domainPort+"/api/admin/v1/captcha", nil)
		if err != nil {
			return err
		}
		request.Host = "admin.cdn.test:" + domainPort
		response, err := domainClient.Do(request)
		if err != nil {
			return err
		}
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("domain portal is not ready")
		}
		return nil
	}); err != nil {
		return err
	}

	masterTaskConfig := filepath.Join(f.temp, "master-task-configs")
	if err = f.writeMasterConfig(masterTaskConfig, deps.dsn, deps.redisAddr, "127.0.0.1:7791", "127.0.0.1:7792"); err != nil {
		return err
	}
	if _, err = f.start("master task", f.binaryDir, env, filepath.Join(f.binaryDir, "cdn-master"), "task", "--conf", masterTaskConfig); err != nil {
		return err
	}
	licenseTaskConfig := filepath.Join(f.temp, "license-task-configs")
	if err = writeLicenseConfig(licenseTaskConfig, licenseDSN, "127.0.0.1:7793"); err != nil {
		return err
	}
	_, err = f.start("license task", f.binaryDir, licenseEnv, licenseBinary, "task", "--conf", licenseTaskConfig)
	return err
}

func createLicenseDatabase(ctx context.Context, masterDSN string) (dsn string, err error) {
	connection, err := pgx.Connect(ctx, masterDSN)
	if err != nil {
		return "", fmt.Errorf("connect temporary database for license fixture: %s", strings.ReplaceAll(err.Error(), fakeDatabasePassword, "[redacted]"))
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = errors.Join(err, connection.Close(closeCtx))
	}()
	if _, err = connection.Exec(ctx, "CREATE DATABASE cdn_go_e2e_license"); err != nil {
		return "", fmt.Errorf("create temporary license database: %w", err)
	}
	parsed, err := url.Parse(masterDSN)
	if err != nil {
		return "", fmt.Errorf("invalid temporary database URL: %s", strings.ReplaceAll(err.Error(), masterDSN, "[redacted]"))
	}
	parsed.Path = "/cdn_go_e2e_license"
	return parsed.String(), nil
}

func writeLicenseConfig(dir, dsn, address string, tlsDirs ...string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	config := fmt.Sprintf(`server:
  rest:
    addr: %q
    timeout: 10s
data:
  database:
    driver: postgres
    source: %q
logger:
  type: std
`, address, dsn)
	tlsDir := ""
	if len(tlsDirs) > 0 {
		tlsDir = tlsDirs[0]
	}
	cert := filepath.Join(tlsDir, "test-only-cert.pem")
	if _, err := os.Stat(cert); err == nil {
		config = strings.Replace(config, "    timeout: 10s", fmt.Sprintf("    timeout: 10s\n    tls:\n      file:\n        cert_path: %q\n        key_path: %q", cert, filepath.Join(tlsDir, "test-only-key.pem")), 1)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "fixture.yaml"), []byte(config), 0600)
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
func waitFrontend(ctx context.Context, process *child, url string, roots ...*x509.CertPool) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	if len(roots) > 0 {
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots[0]}}
	}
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
	database := f.databaseName
	if database == "" {
		database = "cdn_go_e2e"
	}
	if !validBrowserDatabase(database) {
		return dependencies{}, errors.New("invalid isolated browser database name")
	}
	fmt.Println("E2E: starting isolated PostgreSQL 17")
	pgStorage := []string{"--tmpfs", "/var/lib/postgresql/data:rw,size=512m"}
	if f.preserveDatabases {
		pgStorage = []string{"--mount", "type=volume,source=cdn-go-e2e-" + f.runID + "-postgres-data,target=/var/lib/postgresql/data"}
	}
	postgres, err := f.container(ctx, "postgres", "5432", "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24",
		append(pgStorage, "-e", "POSTGRES_DB="+database, "-e", "POSTGRES_USER=e2e", "-e", "POSTGRES_PASSWORD="+fakeDatabasePassword), nil)
	if err != nil {
		return dependencies{}, err
	}
	if err = waitFor(ctx, time.Minute, func() error {
		_, e := output(ctx, "docker", "exec", postgres, "pg_isready", "-h", "127.0.0.1", "-U", "e2e", "-d", database)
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
		dsn:       "postgres://e2e:" + fakeDatabasePassword + "@" + pgAddress + "/" + database + "?sslmode=disable",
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
	var redisStorage []string
	redisCommand := []string{"redis-server", "--save", "", "--appendonly", "no"}
	if f.preserveDatabases {
		redisStorage = []string{"--mount", "type=volume,source=cdn-go-e2e-" + f.runID + "-redis-data,target=/data"}
		redisCommand = []string{"redis-server", "--appendonly", "yes"}
	}
	deps.redis, err = f.container(ctx, "redis", "6379", "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", redisStorage, redisCommand)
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
	deps.redisAddr = redisAddress
	return deps, nil
}

func (f *fixture) migrate(ctx context.Context, apiBinary, configDir string, backendEnv []string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, apiBinary, "migrate", "--conf", configDir)
	cmd.Dir, cmd.Env = filepath.Dir(apiBinary), backendEnv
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

func (f *fixture) writeConfig(dir, dsn, redisAddress string) error {
	return f.writeMasterConfig(dir, dsn, redisAddress, "127.0.0.1:7788", "127.0.0.1:7789")
}

func (f *fixture) writeMasterConfig(dir, dsn, redisAddress, restAddress, sseAddress string, domains ...string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := f.prepareMasterTLS(); err != nil {
		return err
	}
	redirect, err := unusedFixtureAddress()
	if err != nil {
		return err
	}
	communication, err := unusedFixtureAddress()
	if err != nil {
		return err
	}
	if restAddress == "127.0.0.1:7794" || f.databaseName == "cdn_go_e2e_scoped_monitor" {
		f.masterRedirectURL, f.masterCommunicationURL = "http://localhost:"+strings.Split(redirect, ":")[1], "https://127.0.0.1:"+strings.Split(communication, ":")[1]
	}
	storage := filepath.Join(f.temp, "files")
	if err := os.MkdirAll(storage, 0700); err != nil {
		return err
	}
	jwtSigningKey := f.jwtSigningKey
	if jwtSigningKey == "" {
		jwtSigningKey = fakeSigningKey
	}
	config := fmt.Sprintf(`license:
  center_url: %q
  timeout_seconds: 5
server:
  rest:
    addr: %q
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
    addr: %q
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
`, f.licenseCenterURL(), restAddress, sseAddress, redisAddress, dsn, redisAddress, jwtSigningKey, storage)
	adminDomain, userDomain := "localhost", "localhost"
	if len(domains) == 2 {
		adminDomain, userDomain = domains[0], domains[1]
	}
	config += fmt.Sprintf(`portal:
  admin_domain: %q
  user_domain: %q
  http_address: %q
  tls_cert_file: %q
  tls_key_file: %q
  communication:
    address: %q
    ca_file: %q
    cert_file: %q
    key_file: %q
`, adminDomain, userDomain, redirect, f.masterTLS.CertFile, f.masterTLS.KeyFile, communication, f.masterTLS.CAFile, f.masterTLS.CertFile, f.masterTLS.KeyFile)
	return os.WriteFile(filepath.Join(dir, "fixture.yaml"), []byte(config), 0600)
}

func unusedFixtureAddress() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	address := listener.Addr().String()
	return address, listener.Close()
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
	if err := f.refreshBrowserOwner(); err != nil {
		return "", err
	}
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
	f.recordReviewService(name, dir, env, command, args)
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
	if err := f.refreshBrowserOwner(); err != nil {
		return nil, err
	}
	return p, nil
}

func (f *fixture) cleanup() error {
	var errs []error
	ownerValid := true
	if f.databaseName != "" {
		if err := f.refreshBrowserOwner(); err != nil {
			errs = append(errs, err)
			ownerValid = false
		}
	}
	var wait sync.WaitGroup
	processErrors := make(chan error, len(f.children))
	for _, p := range f.children {
		wait.Add(1)
		go func(p *child) {
			defer wait.Done()
			if err := stopChild(p, 8*time.Second, syscall.Kill); err != nil {
				processErrors <- err
			}
		}(p)
	}
	wait.Wait()
	close(processErrors)
	for err := range processErrors {
		errs = append(errs, err)
	}
	for _, dependency := range f.dependencyFixtures {
		if err := dependency.cleanup(); err != nil {
			errs = append(errs, err)
			ownerValid = false
		}
	}
	if f.smtp != nil {
		if err := f.smtp.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if f.preserveDatabases && f.temp != "" {
		if err := f.saveReviewState(); err != nil {
			errs = append(errs, err)
		}
		fmt.Fprintf(os.Stderr, "E2E: retained PostgreSQL/Redis and private reuse state: %s\n", f.temp)
	}
	for _, name := range f.containers {
		if f.preserveDatabases {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		label, err := output(ctx, "docker", "inspect", "--format", `{{index .Config.Labels "cdn-go.e2e.run"}}`, name)
		if err == nil && label == f.runID {
			if _, err = output(ctx, "docker", "rm", "-f", "-v", name); err != nil {
				errs = append(errs, err)
			}
		} else if err == nil && f.databaseName != "" {
			errs = append(errs, errors.New("browser dependency cleanup refused a foreign container label"))
			ownerValid = false
		} else if err != nil && !strings.Contains(err.Error(), "No such") {
			errs = append(errs, err)
		}
		cancel()
	}
	for _, path := range []string{f.runtime, f.temp, f.lock} {
		if path == f.temp && !ownerValid {
			continue
		}
		if path == f.temp && f.preserveDatabases {
			continue
		}
		if path != "" {
			if err := os.RemoveAll(path); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Never signal a reaped child's stale process-group ID. SIGKILL is only for a still-running managed process.
// 正常退出后不再对可能重用的进程组发信号；超时才强制终止，并传播真实清理错误。
func stopChild(p *child, timeout time.Duration, signal func(int, syscall.Signal) error) error {
	select {
	case <-p.exited:
		return nil
	default:
	}
	if err := signal(-p.cmd.Process.Pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("stop %s: %w", p.name, err)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.exited:
		return nil
	case <-timer.C:
	}
	if err := signal(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("kill %s group: %w", p.name, err)
	}
	select {
	case <-p.exited:
		return nil
	case <-time.After(5 * time.Second):
		return fmt.Errorf("managed %s did not exit after forced termination", p.name)
	}
}
