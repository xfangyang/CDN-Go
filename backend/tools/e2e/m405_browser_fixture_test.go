//go:build integration && m405_review

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"debug/elf"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	licenseV1 "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/internal/testtls"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

type m405BrowserDependencies struct {
	DSN               string `json:"dsn"`
	Database          string `json:"database"`
	RedisAddress      string `json:"redisAddress"`
	PostgresContainer string `json:"postgresContainer"`
	RedisContainer    string `json:"redisContainer"`
	RunID             string `json:"runId"`
	ESConfigFile      string `json:"esConfigFile"`
}

// M4-05: initialize only a fresh, explicitly owned UI database, never a retained
// history. Runtime identities and activation exercise the real API and TLS/HMAC.
func TestM405PrepareBrowserFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	raw, err := os.ReadFile(os.Getenv("CDN_M405_DEPENDENCIES"))
	require.NoError(t, err)
	var deps m405BrowserDependencies
	require.NoError(t, json.Unmarshal(raw, &deps))
	clear(raw)
	parsed, err := url.Parse(deps.DSN)
	require.NoError(t, err)
	require.Equal(t, "postgres", parsed.Scheme)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "/cdn_go_m405_ui", parsed.Path)
	require.Equal(t, "cdn_go_m405_ui", deps.Database)
	require.Regexp(t, regexp.MustCompile(`^[a-f0-9]{24}$`), deps.RunID)
	require.Equal(t, "cdn-go-e2e-"+deps.RunID+"-postgres", deps.PostgresContainer)
	require.Equal(t, "cdn-go-e2e-"+deps.RunID+"-redis", deps.RedisContainer)
	require.True(t, strings.HasPrefix(deps.RedisAddress, "127.0.0.1:"))
	for _, name := range []string{deps.PostgresContainer, deps.RedisContainer} {
		m405VerifyOwnedContainer(t, ctx, name, deps.RunID)
	}
	ui := filepath.Clean(os.Getenv("CDN_M405_UI_DIR"))
	require.True(t, filepath.IsAbs(ui))
	require.True(t, strings.HasSuffix(ui, string(filepath.Separator)+"M4-05-final"+string(filepath.Separator)+"ui"))
	root := filepath.Clean(os.Getenv("CDN_M405_SOURCE_ROOT"))
	require.True(t, filepath.IsAbs(root))
	_, err = os.Stat(filepath.Join(root, "backend", "go.mod"))
	require.NoError(t, err)
	binDir := os.Getenv("CDN_M405_BINARY_DIR")
	if binDir == "" {
		binDir = filepath.Join(ui, "run")
	}
	require.True(t, filepath.IsAbs(binDir))
	for _, name := range []string{"runtime.json", "reuse.json", "license-test-only-signing.pem"} {
		_, err = os.Lstat(filepath.Join(ui, name))
		require.ErrorIs(t, err, os.ErrNotExist, "a prepared UI group must be reused, never prepared again")
	}
	for _, name := range []string{"cdn-master", "cdn-license", "cdn-monitor-linux-amd64"} {
		_, err = os.Lstat(filepath.Join(binDir, name))
		require.ErrorIs(t, err, os.ErrNotExist, "refuse to overwrite a runtime binary")
	}
	require.NoError(t, os.MkdirAll(ui, 0700))
	require.NoError(t, os.MkdirAll(binDir, 0700))
	db, err := pgx.Connect(ctx, deps.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	var tables int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&tables))
	require.Zero(t, tables, "only a fresh empty M4-05 UI database may be initialized")
	licenseURL := *parsed
	licenseURL.Path = "/cdn_go_m405_license"
	licenseDB, err := pgx.Connect(ctx, licenseURL.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, licenseDB.Close(context.Background())) })
	require.NoError(t, licenseDB.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&tables))
	require.Zero(t, tables, "existing license history must never be replaced")

	f := &fixture{root: root, temp: ui, runID: deps.RunID, binaryDir: binDir, preserveDatabases: true}
	t.Cleanup(func() {
		for i := len(f.children) - 1; i >= 0; i-- {
			require.NoError(t, stopChild(f.children[i], 10*time.Second, syscall.Kill))
		}
	})
	_, f.masterLicenseKey, err = ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	f.masterTLS = m405MasterTLS(t, filepath.Join(ui, "master-tls"))
	env, err := f.prepareMasterAuth(cleanEnvironment())
	require.NoError(t, err)
	licenseTLS := m405MasterTLS(t, filepath.Join(ui, "license-tls"))
	f.licenseRoots = licenseTLS.Roots
	masterCA, err := os.ReadFile(f.masterTLS.CAFile)
	require.NoError(t, err)
	licenseCA, err := os.ReadFile(licenseTLS.CAFile)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(ui, "test-only-browser-ca.pem"), append(masterCA, licenseCA...), 0600))
	env = append(env, "CDN_MASTER_LICENSE_URL=https://127.0.0.1:7835", "AUDIT_ARCHIVE_DIR="+filepath.Join(ui, "audit"), "CDN_M405_DNS_STUB=http://127.0.0.1:7836")
	env = append(env, "CDN_MASTER_COMMUNICATION_PUBLIC_URL=https://m405-master.test:7834")
	env = append(env, "CDN_M405_REFERENCE_FILE="+filepath.Join(ui, "references.json"))
	env = m405ESEnvironment(t, ctx, deps, ui, env)
	env = m405ReleaseEnvironment(t, ctx, f, root, binDir, env)
	licenseEnv := m405LicenseEnvironment(t, f, deps, env)
	for _, target := range []struct{ name, tags, pkg string }{
		{"cdn-master", "development,m405_review", "./app/admin/service/cmd/server"},
		{"cdn-license", "development", "./app/license/service/cmd/server"},
	} {
		public := base64.RawURLEncoding.EncodeToString(f.masterLicenseKey.Public().(ed25519.PublicKey))
		command := exec.CommandContext(ctx, "go", "build", "-tags="+target.tags, "-trimpath", "-ldflags=-X cdn-go/pkg/licenseclient.VerificationKey="+public, "-o", filepath.Join(binDir, target.name), target.pkg)
		command.Dir, command.Env = filepath.Join(root, "backend"), cleanEnvironment()
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		require.NoError(t, command.Run(), "build current native candidate with the TEST ONLY verification key")
	}
	masterConfig, licenseConfig := filepath.Join(ui, "master-configs"), filepath.Join(ui, "license-configs")
	require.NoError(t, f.writeMasterConfig(masterConfig, deps.DSN, deps.RedisAddress, "127.0.0.1:7832", "127.0.0.1:0"))
	m405FixedPorts(t, filepath.Join(masterConfig, "fixture.yaml"))
	require.NoError(t, writeLicenseConfig(licenseConfig, licenseURL.String(), "127.0.0.1:7835", filepath.Join(ui, "license-tls")))
	require.NoError(t, f.migrate(ctx, filepath.Join(binDir, "cdn-master"), masterConfig, env))
	require.NoError(t, f.migrate(ctx, filepath.Join(binDir, "cdn-license"), licenseConfig, licenseEnv))
	license, err := f.start("license api", binDir, licenseEnv, filepath.Join(binDir, "cdn-license"), "api", "--conf", licenseConfig)
	require.NoError(t, err)
	require.NoError(t, waitFrontend(ctx, license, "https://127.0.0.1:7835/healthz", f.licenseRoots))
	master, err := f.start("master HTTPS api", binDir, env, filepath.Join(binDir, "cdn-master"), "api", "--conf", masterConfig)
	require.NoError(t, err)
	require.NoError(t, waitFrontend(ctx, master, "https://localhost:7832/api/admin/v1/captcha", f.masterTLS.Roots))
	require.NoError(t, f.bootstrapMasterPassword(ctx, "https://localhost:7832", deps.RedisAddress))
	require.NoError(t, m405Activate(ctx, f, deps.DSN, licenseURL.String()))
	require.NoError(t, m405BrowserActors(ctx, db))
	f.recordReviewService("master migrate", binDir, env, filepath.Join(binDir, "cdn-master"), []string{"migrate", "--conf", masterConfig})
	f.recordReviewService("master task", binDir, env, filepath.Join(binDir, "cdn-master"), []string{"task", "--conf", masterConfig})
	m405RetainMonitorFixtureEnvironment(f.reviewServices, ui)
	cache := redis.NewClient(&redis.Options{Addr: deps.RedisAddress})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	var captcha struct {
		ID string `json:"captchaId"`
	}
	client := f.masterHTTPClient(5 * time.Second)
	t.Cleanup(client.CloseIdleConnections)
	status, err := masterJSON(ctx, client, http.MethodGet, "https://localhost:7832/api/admin/v1/captcha", nil, nil, &captcha)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	keys, err := cache.Keys(ctx, "*:captcha:"+captcha.ID).Result()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	prefix := strings.TrimSuffix(keys[0], captcha.ID)
	runtime := map[string]string{
		"postgresContainer": deps.PostgresContainer, "redisContainer": deps.RedisContainer,
		"captchaPrefix": prefix, "userCaptchaPrefix": strings.TrimSuffix(prefix, ":captcha:") + ":user:captcha:",
		"username": "admin", "password": fakePassword,
		"apiURL": "https://localhost:7832", "sseURL": "https://localhost:7832/events", "licenseURL": "https://127.0.0.1:7835/",
		"masterTLSURL": "https://localhost:7832/", "masterHTTPURL": "http://localhost:7833/", "masterCommunicationURL": "https://127.0.0.1:7834/",
		"monitorPublicURL": "https://m405-master.test:7834",
		"masterCAFile":     filepath.Join(ui, "test-only-browser-ca.pem"), "binaryDirectory": binDir,
	}
	m405WritePrivateJSON(t, filepath.Join(ui, "runtime.json"), runtime)
	m405WritePrivateJSON(t, filepath.Join(ui, "reuse.json"), map[string]any{
		"schema": 1, "runId": deps.RunID, "containers": []string{deps.PostgresContainer, deps.RedisContainer},
		"databases": []string{"cdn_go_m405_ui", "cdn_go_m405_license", "cdn_go_m405_tests"}, "services": f.reviewServices,
	})
	var metadata map[string]any
	raw, err = os.ReadFile(os.Getenv("CDN_M405_DEPENDENCIES"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &metadata))
	clear(raw)
	metadata["keyFile"] = filepath.Join(ui, "master-test-only-keys.json")
	m405WritePrivateJSON(t, os.Getenv("CDN_M405_DEPENDENCIES"), metadata)
	t.Log("M4-05 fresh UI identities, TLS, real initial-password/activation and private runtime metadata ready; child processes stop on test cleanup")
}

// M4-05: the generic review manifest intentionally filters task-specific keys.
// Retain both owned adapters explicitly so restart cannot silently become an
// unbound line group and report NO_DNS_TARGET instead of real fixture effects.
func m405RetainMonitorFixtureEnvironment(services map[string]reviewService, ui string) {
	for _, name := range []string{"master HTTPS api", "master task", "master migrate"} {
		services[name].Environment["CDN_M405_DNS_STUB"] = "http://127.0.0.1:7836"
		services[name].Environment["CDN_M405_REFERENCE_FILE"] = filepath.Join(ui, "references.json")
	}
}

func TestM405RetainedReviewEnvironment(t *testing.T) {
	services := map[string]reviewService{}
	for _, name := range []string{"master HTTPS api", "master task", "master migrate"} {
		services[name] = reviewService{Environment: map[string]string{"CDN_MASTER_ES_URL": "https://localhost.test:9200"}}
	}
	m405RetainMonitorFixtureEnvironment(services, "/test-only/M4-05-final/ui")
	for name, service := range services {
		require.Equal(t, "/test-only/M4-05-final/ui/references.json", service.Environment["CDN_M405_REFERENCE_FILE"], name)
		require.Equal(t, "http://127.0.0.1:7836", service.Environment["CDN_M405_DNS_STUB"], name)
		require.Equal(t, "https://localhost.test:9200", service.Environment["CDN_MASTER_ES_URL"], name)
	}
}

// M4-05: retain the test-only issuing CA privately so a read-only dataset reuse
// can renew a leaf without changing the monitor's pinned CA or stable identity.
// The visibly fake leaf uses the same browser SPKI as the existing test helper.
func m405MasterTLS(t *testing.T, directory string) testtls.Material {
	t.Helper()
	require.NoError(t, os.MkdirAll(directory, 0700))
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M405 temporary CA"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(365 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	ca, err = x509.ParseCertificate(caDER)
	require.NoError(t, err)
	seed := sha256.Sum256([]byte("TEST ONLY M2-08 disposable TLS leaf"))
	leafKey, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), seed[:])
	require.NoError(t, err)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "TEST ONLY M405 local server"}, DNSNames: []string{"localhost", "admin.cdn.test", "user.cdn.test", "foreign.cdn.test", "m405-master.test"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(7 * 24 * time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	require.NoError(t, err)
	caPrivate, err := x509.MarshalPKCS8PrivateKey(caKey)
	require.NoError(t, err)
	defer clear(caPrivate)
	leafPrivate, err := x509.MarshalPKCS8PrivateKey(leafKey)
	require.NoError(t, err)
	defer clear(leafPrivate)
	material := testtls.Material{CAFile: filepath.Join(directory, "test-only-ca.pem"), CertFile: filepath.Join(directory, "test-only-cert.pem"), KeyFile: filepath.Join(directory, "test-only-key.pem")}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	for path, body := range map[string][]byte{
		material.CAFile:   caPEM,
		material.CertFile: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		material.KeyFile:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: leafPrivate}),
		filepath.Join(directory, "test-only-ca-key.pem"): pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: caPrivate}),
	} {
		require.NoError(t, os.WriteFile(path, body, 0600))
	}
	material.Roots = x509.NewCertPool()
	require.True(t, material.Roots.AppendCertsFromPEM(caPEM))
	spki, err := x509.MarshalPKIXPublicKey(leafKey.Public())
	require.NoError(t, err)
	digest := sha256.Sum256(spki)
	material.SPKI = base64.StdEncoding.EncodeToString(digest[:])
	return material
}

// M4-05: installation readiness uses a signed, current Linux monitor artifact,
// not the inert Agent fixtures or an unverified executable supplied by a client.
func m405ReleaseEnvironment(t *testing.T, ctx context.Context, f *fixture, root, binDir string, env []string) []string {
	t.Helper()
	artifacts, err := testnodeartifacts.Create(filepath.Join(f.temp, "test-only-m405-node-artifacts"))
	require.NoError(t, err)
	defer clear(artifacts.Private)
	require.NoError(t, artifacts.AddUpgrade())
	const version = "1.0.0-test-only"
	const name = "cdn-monitor-linux-amd64"
	binary := filepath.Join(binDir, name)
	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags=-X main.version="+version, "-o", binary, "./cmd/cdn-monitor")
	build.Dir = filepath.Join(root, "monitor")
	build.Env = m405SetEnvironment(cleanEnvironment(), map[string]string{"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0"})
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	require.NoError(t, build.Run(), "build the actual static monitor candidate for its signed release")
	raw, err := os.ReadFile(binary)
	require.NoError(t, err)
	image, err := elf.NewFile(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, elf.EM_X86_64, image.Machine)
	for _, program := range image.Progs {
		require.NotEqual(t, elf.PT_INTERP, program.Type, "delivery must not depend on a host dynamic loader")
	}
	directory := filepath.Join(f.temp, "test-only-monitor-artifacts", version)
	require.NoError(t, os.MkdirAll(directory, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(directory, name), raw, 0600))
	digest := sha256.Sum256(raw)
	manifest := licenseproto.ReleaseManifest{
		Schema: "v1", Version: version, Channel: "trial", PublishedAt: "2026-11-02T00:00:00Z", MinimumUpgradeVersion: "0.0.0",
		Files: []licenseproto.ReleaseFile{{Name: name, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(raw))}},
	}
	signed, err := licenseproto.SignRelease(manifest, artifacts.Private)
	require.NoError(t, err)
	m405WritePrivateJSON(t, filepath.Join(directory, "manifest.json"), signed)
	catalog := filepath.Join(filepath.Dir(directory), "catalog.json")
	m405WritePrivateJSON(t, catalog, map[string]any{"releases": []map[string]string{{"version": version, "monitor": name}}})
	return m405SetEnvironment(env, map[string]string{
		"CDN_MASTER_NODE_CATALOG_FILE":             artifacts.ConfigFile,
		"CDN_MASTER_RELEASE_PUBLIC_KEY_FILE":       artifacts.KeyFile,
		"CDN_MASTER_MONITOR_ARTIFACT_CATALOG_FILE": catalog,
	})
}

func m405SetEnvironment(env []string, values map[string]string) []string {
	result := make([]string, 0, len(env)+len(values))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if _, replacing := values[name]; !replacing {
			result = append(result, entry)
		}
	}
	for name, value := range values {
		result = append(result, name+"="+value)
	}
	return result
}

// M4-05: test-only identities may access only the newly owned TLS ES instance.
// No host ES environment or historical probe configuration is inherited.
func m405ESEnvironment(t *testing.T, ctx context.Context, deps m405BrowserDependencies, ui string, env []string) []string {
	t.Helper()
	path := filepath.Clean(deps.ESConfigFile)
	require.Equal(t, filepath.Join(filepath.Dir(ui), "es", "private.json"), path)
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.True(t, info.Mode().IsRegular())
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	defer clear(raw)
	var config struct {
		RunID     string `json:"runId"`
		Container string `json:"container"`
		URL       string `json:"url"`
		CAFile    string `json:"caFile"`
		Username  string `json:"username"`
		Password  string `json:"password"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	require.Equal(t, deps.RunID, config.RunID)
	require.Equal(t, "cdn-go-e2e-"+deps.RunID+"-es", config.Container)
	m405VerifyOwnedContainer(t, ctx, config.Container, deps.RunID)
	endpoint, err := url.Parse(config.URL)
	require.NoError(t, err)
	require.Equal(t, "https", endpoint.Scheme)
	require.Equal(t, "127.0.0.1", endpoint.Hostname())
	require.Nil(t, endpoint.User)
	require.Empty(t, endpoint.Path)
	require.Empty(t, endpoint.RawQuery)
	require.Empty(t, endpoint.Fragment)
	require.Equal(t, "m405_master", config.Username)
	require.True(t, strings.HasPrefix(config.Password, "FAKE_M405_"))
	require.Equal(t, filepath.Join(filepath.Dir(path), "certs", "ca.crt"), filepath.Clean(config.CAFile))
	return append(env, "CDN_MASTER_ES_URL="+config.URL, "CDN_MASTER_ES_CA_FILE="+config.CAFile,
		"CDN_MASTER_ES_USERNAME="+config.Username, "CDN_MASTER_ES_PASSWORD="+config.Password)
}

func m405VerifyOwnedContainer(t *testing.T, ctx context.Context, name, runID string) {
	t.Helper()
	command := exec.CommandContext(ctx, "docker", "inspect", "--format", `{{index .Config.Labels "cdn-go.e2e.run"}}|{{index .Config.Labels "cdn-go.e2e.task"}}`, name)
	value, err := command.Output()
	require.NoError(t, err)
	require.Equal(t, runID+"|M4-05", strings.TrimSpace(string(value)))
}

func m405WritePrivateJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(raw, '\n'), 0600))
	clear(raw)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func m405LicenseEnvironment(t *testing.T, f *fixture, deps m405BrowserDependencies, env []string) []string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	defer clear(key)
	keys := filepath.Join(f.temp, "license-test-only-keys.json")
	m405WritePrivateJSON(t, keys, map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}})
	der, err := x509.MarshalPKCS8PrivateKey(f.masterLicenseKey)
	require.NoError(t, err)
	defer clear(der)
	signing := filepath.Join(f.temp, "license-test-only-signing.pem")
	require.NoError(t, os.WriteFile(signing, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600))
	_, releaseKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	defer clear(releaseKey)
	releaseDER, err := x509.MarshalPKCS8PrivateKey(releaseKey)
	require.NoError(t, err)
	defer clear(releaseDER)
	release := filepath.Join(f.temp, "license-test-only-release.pem")
	require.NoError(t, os.WriteFile(release, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: releaseDER}), 0600))
	return append(append([]string{}, env...),
		"CDN_LICENSE_KEYS_FILE="+keys, "CDN_LICENSE_SIGNING_KEY_FILE="+signing,
		"CDN_LICENSE_RELEASE_KEY_FILE="+release, "CDN_LICENSE_RELEASE_DIR="+filepath.Join(f.temp, "test-only-releases"),
		"CDN_LICENSE_REDIS_ADDR="+deps.RedisAddress, "CDN_LICENSE_TASK_REDIS_URI=redis://"+deps.RedisAddress+"/2",
		"CDN_LICENSE_INITIAL_ADMIN_FILE="+filepath.Join(f.temp, "license-test-only-initial.txt"), "CDN_LICENSE_TRUSTED_PROXIES=127.0.0.1/32")
}

func m405FixedPorts(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "  http_address:"):
			lines[i] = `  http_address: "127.0.0.1:7833"`
		case strings.HasPrefix(line, "    address:"):
			lines[i] = `    address: "0.0.0.0:7834"`
		}
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600))
}

func m405BrowserActors(ctx context.Context, db *pgx.Conn) (err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback(context.Background()))
		}
	}()
	hash, err := bcrypt.GenerateFromPassword([]byte(fakePassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	for _, actor := range []struct{ name, kind, role string }{
		{"m405-viewer", "ADMIN", "cdn_viewer"}, {"m405-finance", "ADMIN", "cdn_finance"},
		{"m405-operator", "ADMIN", "cdn_operator"}, {"m405-customer", "CUSTOMER", "cdn_customer"},
	} {
		var id uint32
		if err = tx.QueryRow(ctx, `INSERT INTO sys_users(username,nickname,user_type,tenant_id,status,created_at,updated_at) VALUES($1,$1,$2,0,'NORMAL',now(),now()) RETURNING id`, actor.name, actor.kind).Scan(&id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sys_user_credentials(tenant_id,user_id,identity_type,identifier,credential_type,credential,status,is_primary) VALUES(0,$1,'USERNAME',$2,'PASSWORD_HASH',$3,'ENABLED',true)`, id, actor.name, string(hash)); err != nil {
			return err
		}
		var changed int64
		result, e := tx.Exec(ctx, `INSERT INTO sys_user_roles(tenant_id,user_id,role_id,is_primary) SELECT 0,$1,id,true FROM sys_roles WHERE tenant_id=0 AND code=$2`, id, actor.role)
		if e != nil {
			return e
		}
		changed = result.RowsAffected()
		if changed != 1 {
			return fmt.Errorf("missing TEST ONLY M4-05 actor role")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO cdn_account_security(user_id,must_change_password,version,created_at,updated_at) VALUES($1,false,1,now(),now())`, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func m405Activate(ctx context.Context, f *fixture, masterDSN, licenseDSN string) (err error) {
	db, err := pgx.Connect(ctx, licenseDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(context.Background())) }()
	var customer, template, license uint64
	if err = db.QueryRow(ctx, "INSERT INTO lic_customers(name,notes,revision,created_at,updated_at) VALUES('TEST ONLY M4-05 customer','',1,now(),now()) RETURNING id").Scan(&customer); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_templates(name,duration_days,node_limit,grace_days,offline_lease_hours,features,enabled,revision,created_at,updated_at) VALUES('TEST ONLY M4-05 template',30,100,7,72,'[]',true,1,now(),now()) RETURNING id").Scan(&template); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_licenses(status,duration_days,node_limit,grace_days,offline_lease_hours,features,binding_generation,customer_id,template_id,revision,created_at,updated_at) VALUES('ACTIVE',30,100,7,72,'[]',0,$1,$2,1,now(),now()) RETURNING id", customer, template).Scan(&license); err != nil {
		return err
	}
	activation := "TESTONLYM405TESTONLYM405" // Clearly fake; accepted only by this local TEST ONLY center.
	digest := sha256.Sum256([]byte(activation))
	if _, err = db.Exec(ctx, "INSERT INTO lic_activation_codes(code_hash,purpose,generation,expires_at,license_id,created_at,updated_at) VALUES($1,'INITIAL',1,now()+interval '24 hours',$2,now(),now())", hex.EncodeToString(digest[:]), license); err != nil {
		return err
	}
	master, err := pgx.Connect(ctx, masterDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, master.Close(context.Background())) }()
	var deployment, sealed string
	if err = master.QueryRow(ctx, "SELECT deployment_id,credential_ciphertext FROM cdn_license_runtime WHERE id=1").Scan(&deployment, &sealed); err != nil {
		return err
	}
	credential, err := f.masterSecrets.Open("master:license-instance:"+deployment, sealed)
	if err != nil {
		return err
	}
	defer clear(credential)
	machine, err := f.machineCode()
	if err != nil {
		return err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: f.licenseRoots, MinVersion: tls.VersionTLS12}
	defer transport.CloseIdleConnections()
	remote, err := licenseclient.New("https://127.0.0.1:7835", 5*time.Second, f.masterLicenseKey.Public().(ed25519.PublicKey), transport, false)
	if err != nil {
		return err
	}
	defer remote.Close()
	signed, err := remote.Activate(ctx, &licenseV1.ActivateRequest{ActivationCode: activation, DeploymentId: deployment, MachineCode: machine, MasterVersion: "1.0.0", InstanceCredential: base64.RawURLEncoding.EncodeToString(credential)})
	if err != nil {
		return fmt.Errorf("activate TEST ONLY M4-05 master: %w", err)
	}
	grant, err := licenseproto.VerifyGrant(signed, f.masterLicenseKey.Public().(ed25519.PublicKey))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	defer clear(raw)
	_, err = master.Exec(ctx, "UPDATE cdn_license_runtime SET signed_grant=$1,license_id=$2,binding_generation=$3,last_trusted_at=$4,blocked_reason='',last_error='' WHERE id=1", raw, grant.LicenseID, grant.BindingGeneration, grant.IssuedAt)
	return err
}
