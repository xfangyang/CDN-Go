package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// These are fresh daily-gate dependencies, never aliases for retained milestone data.
type browserDependencyRuntime struct {
	ScopedMonitorRuntime string
	DNSRuntime           string
}

type browserDependencyOwner struct {
	RunID       string                     `json:"runId"`
	ParentRunID string                     `json:"parentRunId"`
	Suite       string                     `json:"suite"`
	Directory   string                     `json:"directory"`
	Database    string                     `json:"database"`
	Containers  []string                   `json:"containers"`
	Processes   []browserDependencyProcess `json:"processes"`
}

type browserDependencyProcess struct {
	Name string `json:"name"`
	PID  int    `json:"pid"`
}

var browserRunID = regexp.MustCompile(`^[a-f0-9]{24}$`)

func validBrowserDatabase(name string) bool {
	return name == "cdn_go_e2e" || name == "cdn_go_e2e_scoped_monitor" || name == "cdn_go_e2e_dns"
}

func (f *fixture) licenseCenterURL() string {
	if f.licenseCenter != "" {
		return f.licenseCenter
	}
	return "https://127.0.0.1:7790"
}

func validateBrowserOwner(owner browserDependencyOwner, directory, runID string) error {
	if !browserRunID.MatchString(runID) || owner.RunID != runID || !browserRunID.MatchString(owner.ParentRunID) || owner.Directory != directory || !filepath.IsAbs(directory) {
		return errors.New("browser dependency owner mismatch")
	}
	wantDatabase := "cdn_go_e2e_" + strings.ReplaceAll(owner.Suite, "-", "_")
	if (owner.Suite != "scoped-monitor" && owner.Suite != "dns") || owner.Database != wantDatabase || filepath.Base(directory) != "browser-"+owner.Suite+"-"+runID {
		return errors.New("browser dependency namespace mismatch")
	}
	for _, name := range owner.Containers {
		if !strings.HasPrefix(name, "cdn-go-e2e-"+runID+"-") {
			return errors.New("browser dependency container mismatch")
		}
	}
	return nil
}

func (f *fixture) writeBrowserOwner(parentRunID, suite string) error {
	owner := browserDependencyOwner{RunID: f.runID, ParentRunID: parentRunID, Suite: suite, Directory: f.temp, Database: f.databaseName, Containers: append([]string{}, f.containers...)}
	for _, process := range f.children {
		owner.Processes = append(owner.Processes, browserDependencyProcess{Name: process.name, PID: process.cmd.Process.Pid})
	}
	if err := validateBrowserOwner(owner, f.temp, f.runID); err != nil {
		return err
	}
	return privateBrowserJSON(filepath.Join(f.temp, "fixture-owner.json"), owner)
}

func (f *fixture) refreshBrowserOwner() error {
	if f.databaseName == "" {
		return nil
	}
	path := filepath.Join(f.temp, "fixture-owner.json")
	resolved, err := filepath.EvalSymlinks(f.temp)
	if err != nil || resolved != f.temp {
		return errors.New("browser dependency directory is unsafe")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return errors.New("browser dependency owner file is missing or unsafe")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var owner browserDependencyOwner
	if err = json.Unmarshal(raw, &owner); err != nil {
		return err
	}
	if err = validateBrowserOwner(owner, f.temp, f.runID); err != nil {
		return err
	}
	return f.writeBrowserOwner(owner.ParentRunID, owner.Suite)
}

func privateBrowserJSON(path string, value any) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return errors.New("browser dependency file is unsafe")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0600)
}

func (f *fixture) prepareBrowserDependencies(ctx context.Context) error {
	f.browserDependencies = &browserDependencyRuntime{}
	suites, err := browserSuites(os.Getenv("CDN_E2E_BROWSER_SUITES"))
	if err != nil {
		return err
	}
	for _, suite := range suites {
		var random [12]byte
		if _, err := rand.Read(random[:]); err != nil {
			return err
		}
		runID := hex.EncodeToString(random[:])
		dependency := &fixture{root: f.root, runID: runID, databaseName: "cdn_go_e2e_" + strings.ReplaceAll(suite, "-", "_"), jwtSigningKey: "FAKE_BROWSER_JWT_" + runID, masterLicenseKey: f.masterLicenseKey}
		dependency.temp = filepath.Join(f.temp, "browser-"+suite+"-"+runID)
		if err := os.Mkdir(dependency.temp, 0700); err != nil {
			return err
		}
		// Register before any process/container starts, including partial startup failures.
		f.dependencyFixtures = append(f.dependencyFixtures, dependency)
		if err := dependency.writeBrowserOwner(f.runID, suite); err != nil {
			return err
		}
		runtimePath, err := dependency.prepareBrowserSuite(ctx, f.binaryDir, f.runID, suite)
		if err != nil {
			return fmt.Errorf("prepare %s browser dependencies: %w", suite, err)
		}
		f.children = append(f.children, dependency.children...)
		if suite == "scoped-monitor" {
			f.browserDependencies.ScopedMonitorRuntime = runtimePath
		} else {
			f.browserDependencies.DNSRuntime = runtimePath
		}
		// The global browser/Node trust file contains only the current run's disposable roots.
		trust, err := os.ReadFile(filepath.Join(dependency.temp, "test-only-browser-ca.pem"))
		if err != nil {
			return err
		}
		file, err := os.OpenFile(filepath.Join(f.temp, "test-only-browser-ca.pem"), os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, writeErr := file.Write(trust)
		if err = errors.Join(writeErr, file.Close()); err != nil {
			return err
		}
	}
	return nil
}

func browserSuites(value string) ([]string, error) {
	switch value {
	case "", "all":
		return []string{"scoped-monitor", "dns"}, nil
	case "dns", "scoped-monitor":
		return []string{value}, nil
	case "none":
		// A caller selecting only generic specs may avoid unused services. Dedicated specs
		// fail on their missing runtime; this never changes default gate test collection.
		return nil, nil
	default:
		return nil, errors.New("CDN_E2E_BROWSER_SUITES must be all, dns, scoped-monitor, or none")
	}
}

func (f *fixture) prepareBrowserSuite(ctx context.Context, sourceBinaryDir, parentRunID, suite string) (string, error) {
	fmt.Printf("E2E: preparing fresh %s API, storage and runtime identity (%s)\n", suite, f.runID)
	f.binaryDir = filepath.Join(f.temp, "run")
	if err := os.Mkdir(f.binaryDir, 0700); err != nil {
		return "", err
	}
	if err := copyBinary(filepath.Join(sourceBinaryDir, "cdn-license"), filepath.Join(f.binaryDir, "cdn-license")); err != nil {
		return "", err
	}
	masterBinary := filepath.Join(f.binaryDir, "cdn-master")
	if suite == "dns" {
		// Only this additional test binary contains the loopback fake-provider factory.
		key := base64.RawURLEncoding.EncodeToString(f.masterLicenseKey.Public().(ed25519.PublicKey))
		if err := f.buildCommand(ctx, "go", "-C", "backend", "build", "-tags=development,m402_review", "-trimpath", "-ldflags=-X cdn-go/pkg/licenseclient.VerificationKey="+key, "-o", masterBinary, "./app/admin/service/cmd/server"); err != nil {
			return "", err
		}
	} else if err := copyBinary(filepath.Join(sourceBinaryDir, "cdn-master"), masterBinary); err != nil {
		return "", err
	}
	centerAddress, err := unusedFixtureAddress()
	if err != nil {
		return "", err
	}
	f.licenseCenter = "https://" + centerAddress
	env, err := f.prepareMasterAuth(append(cleanEnvironment(), "CDN_GO_CRYPTO_KEY="+fakeSigningKey, "AUDIT_ARCHIVE_DIR="+filepath.Join(f.temp, "audit")))
	if err != nil {
		return "", err
	}
	deps, err := f.prepareDependencies(ctx, masterBinary, env)
	if err != nil {
		return "", err
	}
	if err = f.writeBrowserOwner(parentRunID, suite); err != nil {
		return "", err
	}
	if err = f.startBrowserLicenseCenter(ctx, deps, env, centerAddress); err != nil {
		return "", err
	}
	var stubURL string
	if suite == "scoped-monitor" {
		esEnv, err := f.prepareBrowserES(ctx)
		if err != nil {
			return "", err
		}
		env = append(env, esEnv...)
	} else {
		stubURL, err = f.startBrowserDNSStub(ctx, parentRunID)
		if err != nil {
			return "", err
		}
		env = append(env, "CDN_M402_DNS_STUB="+stubURL)
	}
	apiAddress, err := unusedFixtureAddress()
	if err != nil {
		return "", err
	}
	apiURL := "https://localhost:" + strings.Split(apiAddress, ":")[1] + "/"
	configDir := filepath.Join(f.temp, "browser-api-config")
	if err = f.writeMasterConfig(configDir, deps.dsn, deps.redisAddr, apiAddress, "127.0.0.1:0"); err != nil {
		return "", err
	}
	api, err := f.start(suite+" browser API", f.binaryDir, env, masterBinary, "api", "--conf", configDir)
	if err != nil {
		return "", err
	}
	if err = waitFrontend(ctx, api, apiURL+"api/admin/v1/captcha", f.masterTLS.Roots); err != nil {
		return "", err
	}
	if err = f.bootstrapMasterPassword(ctx, strings.TrimSuffix(apiURL, "/"), deps.redisAddr); err != nil {
		return "", err
	}
	if err = f.activateMasterFixture(ctx, deps.dsn, f.licenseDSN); err != nil {
		return "", err
	}
	if err = seedMasterBrowserAccounts(ctx, deps.dsn, f.masterSecrets); err != nil {
		return "", err
	}
	if err = seedM301NodeInventory(ctx, deps.dsn); err != nil {
		return "", err
	}
	metadata := map[string]string{
		"runId": f.runID, "parentRunId": parentRunID, "suite": suite,
		"ownerFile": filepath.Join(f.temp, "fixture-owner.json"),
		"apiURL":    apiURL, "masterTLSURL": apiURL, "sseURL": apiURL + "events", "licenseURL": f.licenseCenterURL(),
		"username": "admin", "password": fakePassword, "redisContainer": deps.redis, "postgresContainer": f.containers[0],
		"masterCAFile": filepath.Join(f.temp, "test-only-browser-ca.pem"),
		"repository":   f.root,
	}
	var captcha struct {
		ID string `json:"captchaId"`
	}
	client := f.masterHTTPClient(5 * time.Second)
	defer client.CloseIdleConnections()
	status, err := masterJSON(ctx, client, http.MethodGet, apiURL+"api/admin/v1/captcha", nil, nil, &captcha)
	if err != nil || status != http.StatusOK || captcha.ID == "" {
		return "", errors.New("isolated browser CAPTCHA readiness failed")
	}
	key, err := output(ctx, "docker", "exec", deps.redis, "redis-cli", "--scan", "--pattern", "*:captcha:"+captcha.ID)
	if err != nil || !strings.HasSuffix(key, ":"+captcha.ID) || strings.Contains(key, "\n") {
		return "", errors.New("isolated browser CAPTCHA namespace missing")
	}
	metadata["captchaPrefix"] = strings.TrimSuffix(key, captcha.ID)
	metadata["userCaptchaPrefix"] = strings.TrimSuffix(metadata["captchaPrefix"], ":captcha:") + ":user:captcha:"
	if suite == "scoped-monitor" {
		if err = privateBrowserJSON(filepath.Join(f.temp, "dependencies.json"), map[string]string{"dsn": deps.dsn}); err != nil {
			return "", err
		}
		if err = f.runBrowserProducer(ctx, "monitor-seed.log", "integration", "^TestM311RealPostgresAndES$", "CDN_M311_REVIEW_DIR="+f.temp); err != nil {
			return "", err
		}
		metadata["monitorManifest"] = filepath.Join(f.temp, "monitor.json")
		metadata["usageDependencies"] = filepath.Join(f.temp, "package-usage-dependencies.json")
		if err = privateBrowserJSON(metadata["usageDependencies"], map[string]string{
			"dsn":                  deps.dsn,
			"keyFile":              filepath.Join(f.temp, "master-test-only-keys.json"),
			"ownerFile":            metadata["ownerFile"],
			"runId":                f.runID,
			"caFile":               metadata["masterCAFile"],
			"esFile":               filepath.Join(f.temp, "es.json"),
			"configSigningKeyFile": filepath.Join(f.temp, "master-test-only-config-signing.pem"),
			"communicationURL":     f.masterCommunicationURL,
		}); err != nil {
			return "", err
		}
	} else {
		metadata["nativeDNSFile"] = filepath.Join(f.temp, "native-dns.json")
		metadata["dnsDependencies"] = filepath.Join(f.temp, "dns-dependencies.json")
		if err = privateBrowserJSON(metadata["dnsDependencies"], map[string]string{"dsn": deps.dsn, "keyFile": filepath.Join(f.temp, "master-test-only-keys.json"), "ownerFile": metadata["ownerFile"], "runId": f.runID, "stubURL": stubURL}); err != nil {
			return "", err
		}
		if _, err = f.start("dns browser task", f.binaryDir, env, masterBinary, "task", "--conf", configDir); err != nil {
			return "", err
		}
	}
	if err = f.writeBrowserOwner(parentRunID, suite); err != nil {
		return "", err
	}
	runtimePath := filepath.Join(f.temp, "browser-runtime.json")
	if err = privateBrowserJSON(runtimePath, metadata); err != nil {
		return "", err
	}
	fmt.Printf("E2E: fresh %s browser dependencies ready; history is not an input\n", suite)
	return runtimePath, nil
}

func (f *fixture) runBrowserProducer(ctx context.Context, logName, tags, selector string, extraEnv ...string) error {
	logPath := filepath.Join(f.temp, logName)
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	command := exec.CommandContext(ctx, "go", "-C", "backend", "test", "-tags="+tags, "-count=1", "-run", selector, "./app/admin/service/internal/data")
	command.Dir, command.Env = f.root, append(cleanEnvironment(), extraEnv...)
	command.Stdout, command.Stderr = log, log
	if err = command.Run(); err != nil {
		// Keep current-run diagnostics after failure cleanup removes every temporary store.
		failureRoot := filepath.Join(f.root, "frontend/admin/vue-vben/.cache/m0-02/fixture-failures")
		if directoryErr := os.MkdirAll(failureRoot, 0700); directoryErr != nil {
			return errors.Join(err, directoryErr)
		}
		failureDir := filepath.Join(failureRoot, f.runID)
		if directoryErr := os.Mkdir(failureDir, 0700); directoryErr != nil {
			return errors.Join(err, directoryErr)
		}
		raw, readErr := os.ReadFile(logPath)
		if readErr != nil {
			return errors.Join(err, readErr)
		}
		retained := filepath.Join(failureDir, logName)
		if writeErr := os.WriteFile(retained, raw, 0600); writeErr != nil {
			return errors.Join(err, writeErr)
		}
		return fmt.Errorf("browser fixture producer failed; inspect current-run diagnostic %s", retained)
	}
	return nil
}

func (f *fixture) startBrowserLicenseCenter(ctx context.Context, deps dependencies, env []string, address string) error {
	dsn, err := createLicenseDatabase(ctx, deps.dsn)
	if err != nil {
		return err
	}
	f.licenseDSN = dsn
	config := filepath.Join(f.temp, "browser-license-config")
	if err = writeLicenseConfig(config, dsn, address, filepath.Join(f.temp, "license-tls")); err != nil {
		return err
	}
	// Each suite has an independent license database, binding, HMAC credential and cache.
	// The disposable issuer verification key is shared with the already built test binary.
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return err
	}
	defer clear(key)
	keyFile := filepath.Join(f.temp, "license-test-only-keys.json")
	if err = privateBrowserJSON(keyFile, map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}}); err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(f.masterLicenseKey)
	if err != nil {
		return err
	}
	defer clear(der)
	signingFile := filepath.Join(f.temp, "license-test-only-signing.pem")
	if err = os.WriteFile(signingFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		return err
	}
	releaseSeed := sha256.Sum256([]byte("TEST ONLY isolated browser release " + f.runID))
	releaseDER, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(releaseSeed[:]))
	if err != nil {
		return err
	}
	defer clear(releaseDER)
	releaseFile := filepath.Join(f.temp, "license-test-only-release.pem")
	if err = os.WriteFile(releaseFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: releaseDER}), 0600); err != nil {
		return err
	}
	licenseEnv := append(append([]string{}, env...), "CDN_LICENSE_KEYS_FILE="+keyFile, "CDN_LICENSE_SIGNING_KEY_FILE="+signingFile, "CDN_LICENSE_REDIS_ADDR="+deps.redisAddr, "CDN_LICENSE_INITIAL_ADMIN_FILE="+filepath.Join(f.temp, "license-test-only-initial.txt"), "CDN_LICENSE_TASK_REDIS_URI=redis://"+deps.redisAddr+"/2", "CDN_LICENSE_RELEASE_KEY_FILE="+releaseFile, "CDN_LICENSE_RELEASE_DIR="+filepath.Join(f.temp, "test-only-releases"))
	binary := filepath.Join(f.binaryDir, "cdn-license")
	if err = f.migrate(ctx, binary, config, licenseEnv); err != nil {
		return err
	}
	center, err := f.start("isolated browser license API", f.binaryDir, licenseEnv, binary, "api", "--conf", config)
	if err != nil {
		return err
	}
	return waitFrontend(ctx, center, f.licenseCenterURL()+"/healthz", f.licenseRoots)
}

func (f *fixture) startBrowserDNSStub(ctx context.Context, parentRunID string) (string, error) {
	if err := f.writeBrowserOwner(parentRunID, "dns"); err != nil {
		return "", err
	}
	state := filepath.Join(f.temp, "native-dns.json")
	if err := privateBrowserJSON(state, map[string]any{"records": map[string]any{}, "creates": 0, "updates": 0, "deletes": 0}); err != nil {
		return "", err
	}
	address, err := unusedFixtureAddress()
	if err != nil {
		return "", err
	}
	stubURL := "http://" + address
	process, err := f.start("isolated native DNS protocol", f.root, cleanEnvironment(), "python3", filepath.Join(f.root, "scripts/tests/m402_dns_stub.py"), "--state", state, "--port", strings.Split(address, ":")[1], "--owner-run-id", f.runID)
	if err != nil {
		return "", err
	}
	if err = waitFrontend(ctx, process, stubURL+"/healthz"); err != nil {
		return "", err
	}
	u, err := url.Parse(stubURL)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return "", errors.New("invalid isolated DNS protocol endpoint")
	}
	return stubURL, nil
}
