//go:build integration && s8_testenv

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	licenseV1 "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/internal/testtls"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// S8 test environment. Every key, certificate, activation code and password is
// generated here, on the target host, and is TEST ONLY: never reuse it for a
// production deployment. Nothing secret is printed; the administrator
// password is written to a root-only file.
type s8Settings struct {
	State, Source, DSN, LicenseDSN, Redis string
	AdminDomain, UserDomain, CommURL      string
	CertIPs                               []net.IP
	HTTPSListen, HTTPListen, CommListen   string
	Runtime, Filebeat, Version            string
	// Vendor* point a rehearsal install at an existing license center, which plays the seller;
	// the master is then left unactivated. Empty: the environment brings and activates its own.
	VendorURL, VendorKey, VendorCA string
}

func s8Env(t *testing.T, name, fallback string) string {
	t.Helper()
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		value = fallback
	}
	require.NotEmpty(t, value, name+" is required")
	return value
}

func s8Load(t *testing.T) s8Settings {
	t.Helper()
	s := s8Settings{
		State: filepath.Clean(s8Env(t, "CDN_S8_STATE", "")), Source: filepath.Clean(s8Env(t, "CDN_S8_SOURCE_ROOT", "")),
		DSN: s8Env(t, "CDN_S8_DSN", ""), Redis: s8Env(t, "CDN_S8_REDIS", ""),
		AdminDomain: s8Env(t, "CDN_S8_ADMIN_DOMAIN", ""), UserDomain: s8Env(t, "CDN_S8_USER_DOMAIN", ""), CommURL: s8Env(t, "CDN_S8_COMM_URL", ""),
		HTTPSListen: s8Env(t, "CDN_S8_HTTPS_LISTEN", "0.0.0.0:443"), HTTPListen: s8Env(t, "CDN_S8_HTTP_LISTEN", "0.0.0.0:80"),
		CommListen: s8Env(t, "CDN_S8_COMM_LISTEN", "0.0.0.0:18443"),
		Runtime:    filepath.Clean(s8Env(t, "CDN_S8_RUNTIME", "")), Filebeat: filepath.Clean(s8Env(t, "CDN_S8_FILEBEAT", "")),
		Version: s8Env(t, "CDN_S8_VERSION", "0.8.0"),
	}
	s.VendorURL = strings.TrimSpace(os.Getenv("CDN_S8_VENDOR_LICENSE_URL"))
	if s.VendorURL == "" {
		s.LicenseDSN = s8Env(t, "CDN_S8_LICENSE_DSN", "")
	} else {
		s.VendorKey, s.VendorCA = s8Env(t, "CDN_S8_VENDOR_LICENSE_KEY", ""), os.Getenv("CDN_S8_VENDOR_LICENSE_CA_FILE")
		key, e := base64.RawURLEncoding.DecodeString(s.VendorKey)
		require.NoError(t, e, "CDN_S8_VENDOR_LICENSE_KEY must be base64url")
		require.Len(t, key, ed25519.PublicKeySize)
		require.True(t, strings.HasPrefix(s.VendorURL, "https://"), "the license center must be https")
	}
	for _, path := range []string{s.State, s.Source, s.Runtime, s.Filebeat} {
		require.True(t, filepath.IsAbs(path), "absolute paths only")
	}
	for _, value := range strings.Split(os.Getenv("CDN_S8_CERT_IPS"), ",") {
		if value = strings.TrimSpace(value); value != "" {
			ip := net.ParseIP(value)
			require.NotNil(t, ip, "invalid CDN_S8_CERT_IPS entry")
			s.CertIPs = append(s.CertIPs, ip)
		}
	}
	parsed, err := url.Parse(s.CommURL)
	require.NoError(t, err)
	require.Equal(t, "https", parsed.Scheme)
	if ip := net.ParseIP(parsed.Hostname()); ip != nil {
		found := false
		for _, value := range s.CertIPs {
			found = found || value.Equal(ip)
		}
		require.True(t, found, "the communication IP must be listed in CDN_S8_CERT_IPS")
	}
	return s
}

// TestS8PrepareTestEnvironment prepares a fresh master (and, unless an existing one is
// named, a license center) for the real-server test. It refuses to reuse a state
// directory or a non-empty database.
func TestS8PrepareTestEnvironment(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Minute)
	defer cancel()
	s := s8Load(t)
	_, err := os.Lstat(filepath.Join(s.State, "admin-login.txt"))
	require.ErrorIs(t, err, os.ErrNotExist, "an S8 environment already exists here; never prepare it twice")
	require.NoError(t, os.MkdirAll(s.State, 0700))
	require.NoError(t, os.Chmod(s.State, 0700))
	external := s.VendorURL != ""
	databases := []string{s.DSN, s.LicenseDSN}
	if external {
		databases = databases[:1]
	}
	for _, dsn := range databases {
		db, e := pgx.Connect(ctx, dsn)
		require.NoError(t, e)
		var tables int
		require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&tables))
		require.NoError(t, db.Close(ctx))
		require.Zero(t, tables, "only a fresh empty database may be initialized")
	}
	binDir := filepath.Join(s.State, "bin")
	require.NoError(t, os.MkdirAll(binDir, 0700))
	f := &fixture{root: s.Source, temp: s.State, runID: "s8", binaryDir: binDir, preserveDatabases: true, licenseCenter: "https://127.0.0.1:7855"}
	if external {
		f.licenseCenter = s.VendorURL
	}
	t.Cleanup(func() {
		for i := len(f.children) - 1; i >= 0; i-- {
			if e := stopChild(f.children[i], 20*time.Second, syscall.Kill); e != nil {
				t.Logf("stop %s: %v", f.children[i].name, e)
			}
		}
	})
	f.jwtSigningKey = s8Random(t, 48)
	_, f.masterLicenseKey, err = ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	names := []string{s.AdminDomain, s.UserDomain, "localhost"}
	f.masterTLS = s8TLS(t, filepath.Join(s.State, "master-tls"), "TEST ONLY S8 master CA", names, append([]net.IP{net.ParseIP("127.0.0.1")}, s.CertIPs...))
	env, err := f.prepareMasterAuth(cleanEnvironment())
	require.NoError(t, err)
	// testtls material expires in hours; replace it with long-lived TEST ONLY roots.
	license := s8TLS(t, filepath.Join(s.State, "license-tls"), "TEST ONLY S8 license CA", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	f.licenseRoots = license.Roots
	catalog, releasePublic, releaseKey := s8NodeRelease(t, ctx, s, binDir)
	env = s8Set(env, map[string]string{
		"CDN_MASTER_LICENSE_URL": f.licenseCenter, "CDN_MASTER_COMMUNICATION_PUBLIC_URL": s.CommURL,
		"AUDIT_ARCHIVE_DIR": filepath.Join(s.State, "audit"), "CDN_MASTER_NODE_CATALOG_FILE": catalog,
		"CDN_MASTER_RELEASE_PUBLIC_KEY_FILE": releasePublic,
	})
	var licenseEnv []string
	if external {
		// An empty CA file means the system roots.
		env = s8Set(env, map[string]string{"CDN_MASTER_LICENSE_CA_FILE": s.VendorCA})
	} else {
		licenseEnv = s8LicenseEnvironment(t, f, s, env, releaseKey)
	}
	s8Build(t, ctx, f, s, binDir)

	masterConfig, licenseConfig := filepath.Join(s.State, "master-configs"), filepath.Join(s.State, "license-configs")
	require.NoError(t, f.writeMasterConfig(masterConfig, s.DSN, s.Redis, s.HTTPSListen, "127.0.0.1:0", s.AdminDomain, s.UserDomain))
	s8Listeners(t, filepath.Join(masterConfig, "fixture.yaml"), s.HTTPListen, s.CommListen)
	require.NoError(t, f.migrate(ctx, filepath.Join(binDir, "cdn-master"), masterConfig, env))
	if !external {
		require.NoError(t, writeLicenseConfig(licenseConfig, s.LicenseDSN, "127.0.0.1:7855", filepath.Join(s.State, "license-tls")))
		require.NoError(t, f.migrate(ctx, filepath.Join(binDir, "cdn-license"), licenseConfig, licenseEnv))
		licenseProcess, e := f.start("license api", binDir, licenseEnv, filepath.Join(binDir, "cdn-license"), "api", "--conf", licenseConfig)
		require.NoError(t, e)
		require.NoError(t, waitFrontend(ctx, licenseProcess, "https://127.0.0.1:7855/healthz", f.licenseRoots))
	}
	master, err := f.start("master api", binDir, env, filepath.Join(binDir, "cdn-master"), "api", "--conf", masterConfig)
	require.NoError(t, err)
	client := s8Client(f.masterTLS.Roots, s.HTTPSListen)
	defer client.CloseIdleConnections()
	endpoint := "https://" + s.AdminDomain
	if _, port, _ := net.SplitHostPort(s.HTTPSListen); port != "443" {
		endpoint += ":" + port
	}
	require.NoError(t, waitFor(ctx, 90*time.Second, func() error {
		select {
		case <-master.exited:
			return errors.New("master exited before readiness")
		default:
		}
		status, e := masterJSON(ctx, client, http.MethodGet, endpoint+"/api/admin/v1/captcha", nil, nil, nil)
		if e == nil && status != http.StatusOK {
			e = fmt.Errorf("captcha HTTP %d", status)
		}
		return e
	}))
	// A rehearsal install keeps the generated initial password and stays unactivated,
	// so the owner goes through first sign-in and activation in the portal.
	var account string
	if external {
		_, err = os.Stat(f.masterInitialFile)
		require.NoError(t, err, "the initial administrator file")
		account = "initial password (changed at first sign-in): cat " + f.masterInitialFile
	} else {
		password := s8Random(t, 20) + "-S8a!"
		require.NoError(t, s8InitialPassword(ctx, f, client, endpoint, s.Redis, password))
		require.NoError(t, s8Activate(ctx, f, s.DSN, s.LicenseDSN))
		account = "password: " + password
	}
	f.recordReviewService("master task", binDir, env, filepath.Join(binDir, "cdn-master"), []string{"task", "--conf", masterConfig})

	s8Units(t, s, f.reviewServices)
	s8Bootstrap(t, s, releasePublic)
	login := fmt.Sprintf("TEST ONLY S8 environment, never production.\nadmin portal: https://%s/admin/\nuser portal:  https://%s/\nusername: admin\n%s\nnode communication: %s\ntest CA (import to trust the portals): %s\n",
		s.AdminDomain, s.UserDomain, account, s.CommURL, f.masterTLS.CAFile)
	require.NoError(t, os.WriteFile(filepath.Join(s.State, "admin-login.txt"), []byte(login), 0600))
	t.Log("S8 test environment prepared; install the generated systemd units to run it")
}

func s8Random(t *testing.T, size int) string {
	t.Helper()
	raw := make([]byte, size)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(raw)[:size]
}

func s8Set(env []string, values map[string]string) []string {
	out := make([]string, 0, len(env)+len(values))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := values[name]; !replaced {
			out = append(out, entry)
		}
	}
	for name, value := range values {
		out = append(out, name+"="+value)
	}
	return out
}

func s8WriteKey(t *testing.T, path string, key any) {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	defer clear(der)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600))
}

// s8TLS writes a one-year TEST ONLY CA and server leaf with a random key.
func s8TLS(t *testing.T, directory, caName string, names []string, ips []net.IP) testtls.Material {
	t.Helper()
	require.NoError(t, os.MkdirAll(directory, 0700))
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	serial := func() *big.Int {
		value, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
		require.NoError(t, e)
		return value
	}
	ca := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: caName}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(366 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	ca, err = x509.ParseCertificate(caDER)
	require.NoError(t, err)
	leaf := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names, IPAddresses: ips, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(365 * 24 * time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	require.NoError(t, err)
	material := testtls.Material{CAFile: filepath.Join(directory, "test-only-ca.pem"), CertFile: filepath.Join(directory, "test-only-cert.pem"), KeyFile: filepath.Join(directory, "test-only-key.pem")}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	require.NoError(t, os.WriteFile(material.CAFile, caPEM, 0600))
	require.NoError(t, os.WriteFile(material.CertFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), 0600))
	s8WriteKey(t, material.KeyFile, leafKey)
	// The CA key is not kept: a new leaf means preparing a new environment.
	material.Roots = x509.NewCertPool()
	require.True(t, material.Roots.AppendCertsFromPEM(caPEM))
	return material
}

func s8LicenseEnvironment(t *testing.T, f *fixture, s s8Settings, env []string, releaseKey ed25519.PrivateKey) []string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	defer clear(key)
	keys := filepath.Join(s.State, "license-test-only-keys.json")
	raw, err := json.Marshal(map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(keys, raw, 0600))
	clear(raw)
	signing, release := filepath.Join(s.State, "license-test-only-signing.pem"), filepath.Join(s.State, "license-test-only-release.pem")
	s8WriteKey(t, signing, f.masterLicenseKey)
	s8WriteKey(t, release, releaseKey)
	return s8Set(env, map[string]string{
		"CDN_LICENSE_KEYS_FILE": keys, "CDN_LICENSE_SIGNING_KEY_FILE": signing,
		"CDN_LICENSE_RELEASE_KEY_FILE": release, "CDN_LICENSE_RELEASE_DIR": filepath.Join(s.State, "license-releases"),
		"CDN_LICENSE_REDIS_ADDR": s.Redis, "CDN_LICENSE_TASK_REDIS_URI": "redis://" + s.Redis + "/2",
		"CDN_LICENSE_INITIAL_ADMIN_FILE": filepath.Join(s.State, "license-test-only-initial.txt"), "CDN_LICENSE_TRUSTED_PROXIES": "127.0.0.1/32",
	})
}

// s8NodeRelease signs the real three-component node release with a TEST ONLY release key.
func s8NodeRelease(t *testing.T, ctx context.Context, s s8Settings, binDir string) (catalog, publicFile string, private ed25519.PrivateKey) {
	t.Helper()
	root := filepath.Join(s.State, "node-artifacts")
	release := filepath.Join(root, s.Version)
	require.NoError(t, os.MkdirAll(release, 0700))
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, err)
	publicFile = filepath.Join(root, "release-public.pem")
	require.NoError(t, os.WriteFile(publicFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600))
	// Kept on this host (root only): later releases, including the monitor, are signed with it.
	s8WriteKey(t, filepath.Join(s.State, "release-signing.pem"), private)
	agent := filepath.Join(release, "cdn-agent-linux-amd64")
	command := exec.CommandContext(ctx, "go", "build", "-tags=production", "-trimpath", "-ldflags=-s -w -X main.version="+s.Version, "-o", agent, "./cmd/cdn-agent")
	command.Dir, command.Env = filepath.Join(s.Source, "agent"), append(cleanEnvironment(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	require.NoError(t, command.Run(), "build node agent")
	components := nodeartifacts.Components{Agent: filepath.Base(agent), OpenResty: filepath.Base(s.Runtime), Filebeat: filepath.Base(s.Filebeat)}
	for _, source := range []string{s.Runtime, s.Filebeat} {
		require.NoError(t, s8Copy(source, filepath.Join(release, filepath.Base(source))))
	}
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: s.Version, Channel: "stable", PublishedAt: time.Now().UTC().Format(time.RFC3339), MinimumUpgradeVersion: "0.0.0"}
	for _, name := range []string{components.Agent, components.OpenResty, components.Filebeat} {
		raw, e := os.ReadFile(filepath.Join(release, name))
		require.NoError(t, e)
		sum := sha256.Sum256(raw)
		manifest.Files = append(manifest.Files, licenseproto.ReleaseFile{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))})
	}
	signed, err := licenseproto.SignRelease(manifest, private)
	require.NoError(t, err)
	raw, err := json.Marshal(signed)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(release, "manifest.json"), raw, 0600))
	raw, err = json.Marshal(nodeartifacts.Config{Releases: []nodeartifacts.Entry{{Version: s.Version, Components: components}}})
	require.NoError(t, err)
	catalog = filepath.Join(root, "catalog.json")
	require.NoError(t, os.WriteFile(catalog, raw, 0600))
	return catalog, publicFile, private
}

func s8Copy(source, target string) (err error) {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	_, err = io.Copy(out, in)
	return err
}

// s8Build compiles production portals and binaries with the TEST ONLY license verification key.
func s8Build(t *testing.T, ctx context.Context, f *fixture, s s8Settings, binDir string) {
	t.Helper()
	public := s.VendorKey
	if public == "" {
		public = base64.RawURLEncoding.EncodeToString(f.masterLicenseKey.Public().(ed25519.PublicKey))
	}
	// Public key: rebuild-master.sh reads it back.
	require.NoError(t, os.WriteFile(filepath.Join(s.State, "license-verify-key"), []byte(public), 0600))
	// CDN_S8_NATIVE=1 builds for this machine (for example arm64 without Docker) with the same embedded portals.
	args, dist := []string{}, filepath.Join(s.Source, "dist")
	if os.Getenv("CDN_S8_NATIVE") == "1" {
		args, dist = []string{"--native"}, filepath.Join(dist, "native")
	}
	command := exec.CommandContext(ctx, "./scripts/build.sh", args...)
	command.Dir, command.Env = s.Source, append(cleanEnvironment(), "CDN_LICENSE_VERIFY_KEY="+public)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	require.NoError(t, command.Run(), "build production master and license center")
	for _, name := range []string{"cdn-master", "cdn-license"} {
		require.NoError(t, s8Copy(filepath.Join(dist, name), filepath.Join(binDir, name)))
		require.NoError(t, os.Chmod(filepath.Join(binDir, name), 0700))
	}
}

func s8Listeners(t *testing.T, path, httpListen, commListen string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "  http_address:"):
			lines[i] = fmt.Sprintf("  http_address: %q", httpListen)
		case strings.HasPrefix(line, "    address:"):
			lines[i] = fmt.Sprintf("    address: %q", commListen)
		case strings.HasPrefix(line, "      origins:"):
			lines[i] = "      origins: []"
		}
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600))
}

// s8Client reaches the local portal listener while keeping the real portal Host and SNI.
func s8Client(roots *x509.CertPool, listen string) *http.Client {
	_, port, _ := net.SplitHostPort(listen)
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
		},
	}}
}

func s8InitialPassword(ctx context.Context, f *fixture, client *http.Client, endpoint, redisAddress, password string) (err error) {
	initial, err := os.ReadFile(f.masterInitialFile)
	if err != nil {
		return errors.New("read master initial password")
	}
	defer clear(initial)
	cache := redis.NewClient(&redis.Options{Addr: redisAddress})
	defer func() { err = errors.Join(err, cache.Close()) }()
	result, status, err := masterLogin(ctx, client, cache, endpoint, "admin", "admin", strings.TrimSpace(string(initial)))
	if err != nil {
		return err
	}
	if status != http.StatusOK || !result.MustChange || result.Initial == "" {
		return fmt.Errorf("master initial-password gate was not enforced (HTTP %d)", status)
	}
	encoded, err := masterPassword(password)
	if err != nil {
		return err
	}
	status, err = masterJSON(ctx, client, http.MethodPost, endpoint+"/api/admin/v1/initial-password", map[string]any{"ticket": result.Initial, "newPassword": encoded}, nil, nil)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("initial-password completion HTTP %d", status)
	}
	if err == nil {
		err = os.Remove(f.masterInitialFile)
	}
	return err
}

// s8Activate issues a TEST ONLY license in the local center and activates the master through the real API.
func s8Activate(ctx context.Context, f *fixture, masterDSN, licenseDSN string) (err error) {
	db, err := pgx.Connect(ctx, licenseDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(context.Background())) }()
	var customer, template, license uint64
	if err = db.QueryRow(ctx, "INSERT INTO lic_customers(name,notes,revision,created_at,updated_at) VALUES('TEST ONLY S8 customer','',1,now(),now()) RETURNING id").Scan(&customer); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_templates(name,duration_days,node_limit,grace_days,offline_lease_hours,features,enabled,revision,created_at,updated_at) VALUES('TEST ONLY S8 template',365,20,7,72,'[]',true,1,now(),now()) RETURNING id").Scan(&template); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_licenses(status,duration_days,node_limit,grace_days,offline_lease_hours,features,binding_generation,customer_id,template_id,revision,created_at,updated_at) VALUES('ACTIVE',365,20,7,72,'[]',0,$1,$2,1,now(),now()) RETURNING id", customer, template).Scan(&license); err != nil {
		return err
	}
	raw := make([]byte, 12) // 24 characters, the activation code length.
	if _, err = rand.Read(raw); err != nil {
		return err
	}
	activation := strings.ToUpper(hex.EncodeToString(raw))
	digest := sha256.Sum256([]byte(activation))
	if _, err = db.Exec(ctx, "INSERT INTO lic_activation_codes(code_hash,purpose,generation,expires_at,license_id,created_at,updated_at) VALUES($1,'INITIAL',1,now()+interval '1 hour',$2,now(),now())", hex.EncodeToString(digest[:]), license); err != nil {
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
	remote, err := licenseclient.New(f.licenseCenter, 5*time.Second, f.masterLicenseKey.Public().(ed25519.PublicKey), transport, false)
	if err != nil {
		return err
	}
	defer remote.Close()
	signed, err := remote.Activate(ctx, &licenseV1.ActivateRequest{ActivationCode: activation, DeploymentId: deployment, MachineCode: machine, MasterVersion: "1.0.0", InstanceCredential: base64.RawURLEncoding.EncodeToString(credential)})
	if err != nil {
		return fmt.Errorf("activate TEST ONLY S8 master: %w", err)
	}
	grant, err := licenseproto.VerifyGrant(signed, f.masterLicenseKey.Public().(ed25519.PublicKey))
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	_, err = master.Exec(ctx, "UPDATE cdn_license_runtime SET signed_grant=$1,license_id=$2,binding_generation=$3,last_trusted_at=$4,blocked_reason='',last_error='' WHERE id=1", encoded, grant.LicenseID, grant.BindingGeneration, grant.IssuedAt)
	return err
}

// s8Units writes systemd units and root-only environment files (paths only, no inline secrets).
func s8Units(t *testing.T, s s8Settings, services map[string]reviewService) {
	t.Helper()
	dir := filepath.Join(s.State, "systemd")
	require.NoError(t, os.MkdirAll(dir, 0700))
	units := map[string]string{"license api": "cdn-s8-license-api", "master api": "cdn-s8-master-api", "master task": "cdn-s8-master-task"}
	if s.VendorURL != "" {
		delete(units, "license api")
	}
	for name, unit := range units {
		service, ok := services[name]
		require.True(t, ok, "missing service "+name)
		keys := make([]string, 0, len(service.Environment))
		for key := range service.Environment {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var env strings.Builder
		for _, key := range keys {
			value := service.Environment[key]
			require.NotContains(t, value, "\n")
			env.WriteString(key + "=" + value + "\n")
		}
		envFile := filepath.Join(s.State, unit+".env")
		require.NoError(t, os.WriteFile(envFile, []byte(env.String()), 0600))
		after := "docker.service"
		if strings.HasPrefix(name, "master") && s.VendorURL == "" {
			after += " cdn-s8-license-api.service"
		}
		body := fmt.Sprintf("[Unit]\nDescription=CDN-Go S8 TEST ONLY %s\nAfter=network-online.target %s\nWants=network-online.target\n\n[Service]\nType=simple\nWorkingDirectory=%s\nEnvironmentFile=%s\nExecStart=%s %s\nRestart=always\nRestartSec=5\nLimitNOFILE=65536\n\n[Install]\nWantedBy=multi-user.target\n",
			name, after, service.Directory, envFile, service.Command, strings.Join(service.Args, " "))
		require.NoError(t, os.WriteFile(filepath.Join(dir, unit+".service"), []byte(body), 0600))
	}
}

// s8Bootstrap keeps the public trust material the node operator copies to /root/cdn-bootstrap.
func s8Bootstrap(t *testing.T, s s8Settings, releasePublic string) {
	t.Helper()
	dir := filepath.Join(s.State, "node-bootstrap")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(t, s8Copy(filepath.Join(s.State, "master-tls", "test-only-ca.pem"), filepath.Join(dir, "communication-ca.pem")))
	require.NoError(t, s8Copy(releasePublic, filepath.Join(dir, "release-public.pem")))
	raw, err := os.ReadFile(filepath.Join(dir, "communication-ca.pem"))
	require.NoError(t, err)
	block, _ := pem.Decode(raw)
	require.NotNil(t, block)
	sum := sha256.Sum256(block.Bytes)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "communication-ca.sha256"), []byte(hex.EncodeToString(sum[:])+"\n"), 0600))
}
