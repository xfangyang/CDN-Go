//go:build integration && m406_review

package main

import (
	"cdn-go/internal/testtls"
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
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	licenseV1 "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

type m406BrowserDependencies struct {
	DSN               string `json:"dsn"`
	Database          string `json:"database"`
	RedisAddress      string `json:"redisAddress"`
	PostgresContainer string `json:"postgresContainer"`
	RedisContainer    string `json:"redisContainer"`
	RunID             string `json:"runId"`
}

// M4-06: initialize only a fresh, explicitly owned UI database, never a retained
// history. Runtime identities and activation exercise the real API and TLS/HMAC.
func TestM406PrepareBrowserFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	raw, err := os.ReadFile(os.Getenv("CDN_M406_DEPENDENCIES"))
	require.NoError(t, err)
	var deps m406BrowserDependencies
	require.NoError(t, json.Unmarshal(raw, &deps))
	clear(raw)
	parsed, err := url.Parse(deps.DSN)
	require.NoError(t, err)
	require.Equal(t, "postgres", parsed.Scheme)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "/cdn_go_m406_ui", parsed.Path)
	require.Equal(t, "cdn_go_m406_ui", deps.Database)
	require.Regexp(t, regexp.MustCompile(`^[a-f0-9]{24}$`), deps.RunID)
	require.Equal(t, "cdn-go-e2e-"+deps.RunID+"-postgres", deps.PostgresContainer)
	require.Equal(t, "cdn-go-e2e-"+deps.RunID+"-redis", deps.RedisContainer)
	require.True(t, strings.HasPrefix(deps.RedisAddress, "127.0.0.1:"))
	ui := filepath.Clean(os.Getenv("CDN_M406_UI_DIR"))
	require.True(t, filepath.IsAbs(ui))
	require.True(t, strings.HasSuffix(ui, string(filepath.Separator)+"M4-06-final"+string(filepath.Separator)+"ui"))
	root := filepath.Clean(os.Getenv("CDN_M406_SOURCE_ROOT"))
	require.True(t, filepath.IsAbs(root))
	_, err = os.Stat(filepath.Join(root, "backend", "go.mod"))
	require.NoError(t, err)
	binDir := os.Getenv("CDN_M406_BINARY_DIR")
	if binDir == "" {
		binDir = filepath.Join(ui, "run")
	}
	require.True(t, filepath.IsAbs(binDir))
	for _, name := range []string{"runtime.json", "reuse.json", "license-test-only-signing.pem"} {
		_, err = os.Lstat(filepath.Join(ui, name))
		require.ErrorIs(t, err, os.ErrNotExist, "a prepared UI group must be reused, never prepared again")
	}
	for _, name := range []string{"cdn-master", "cdn-license"} {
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
	require.Zero(t, tables, "only a fresh empty M4-06 UI database may be initialized")
	licenseURL := *parsed
	licenseURL.Path = "/cdn_go_m406_license"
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
	f.masterTLS = m406MasterTLS(t, filepath.Join(ui, "master-tls"))
	env, err := f.prepareMasterAuth(cleanEnvironment())
	licenseTLS := m406MasterTLS(t, filepath.Join(ui, "license-tls"))
	f.licenseRoots = licenseTLS.Roots
	masterCA, caErr := os.ReadFile(f.masterTLS.CAFile)
	require.NoError(t, caErr)
	licenseCA, caErr := os.ReadFile(licenseTLS.CAFile)
	require.NoError(t, caErr)
	require.NoError(t, os.WriteFile(filepath.Join(ui, "test-only-browser-ca.pem"), append(masterCA, licenseCA...), 0600))
	require.NoError(t, err)
	env = append(env, "CDN_MASTER_LICENSE_URL=https://127.0.0.1:7855", "AUDIT_ARCHIVE_DIR="+filepath.Join(ui, "audit"), "CDN_MASTER_COMMUNICATION_PUBLIC_URL=https://127.0.0.1:7854")
	licenseEnv := m406LicenseEnvironment(t, f, deps, env)
	for _, target := range []struct{ name, tags, pkg string }{
		{"cdn-master", "development", "./app/admin/service/cmd/server"},
		{"cdn-license", "development", "./app/license/service/cmd/server"},
	} {
		public := base64.RawURLEncoding.EncodeToString(f.masterLicenseKey.Public().(ed25519.PublicKey))
		command := exec.CommandContext(ctx, "go", "build", "-tags="+target.tags, "-trimpath", "-ldflags=-X cdn-go/pkg/licenseclient.VerificationKey="+public, "-o", filepath.Join(binDir, target.name), target.pkg)
		command.Dir, command.Env = filepath.Join(root, "backend"), cleanEnvironment()
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		require.NoError(t, command.Run(), "build current native candidate with the TEST ONLY verification key")
	}
	masterConfig, licenseConfig := filepath.Join(ui, "master-configs"), filepath.Join(ui, "license-configs")
	require.NoError(t, f.writeMasterConfig(masterConfig, deps.DSN, deps.RedisAddress, "127.0.0.1:7852", "127.0.0.1:0"))
	m406FixedPorts(t, filepath.Join(masterConfig, "fixture.yaml"))
	require.NoError(t, writeLicenseConfig(licenseConfig, licenseURL.String(), "127.0.0.1:7855", filepath.Join(ui, "license-tls")))
	require.NoError(t, f.migrate(ctx, filepath.Join(binDir, "cdn-master"), masterConfig, env))
	require.NoError(t, f.migrate(ctx, filepath.Join(binDir, "cdn-license"), licenseConfig, licenseEnv))
	license, err := f.start("license api", binDir, licenseEnv, filepath.Join(binDir, "cdn-license"), "api", "--conf", licenseConfig)
	require.NoError(t, err)
	require.NoError(t, waitFrontend(ctx, license, "https://127.0.0.1:7855/healthz", f.licenseRoots))
	master, err := f.start("master HTTPS api", binDir, env, filepath.Join(binDir, "cdn-master"), "api", "--conf", masterConfig)
	require.NoError(t, err)
	require.NoError(t, waitFrontend(ctx, master, "https://localhost:7852/api/admin/v1/captcha", f.masterTLS.Roots))
	require.NoError(t, f.bootstrapMasterPassword(ctx, "https://localhost:7852", deps.RedisAddress))
	require.NoError(t, m406Activate(ctx, f, deps.DSN, licenseURL.String()))
	require.NoError(t, m406BrowserActors(ctx, db))
	m406WritePrivateJSON(t, filepath.Join(ui, "seed.json"), m406SeedNodes(t, ctx, db))
	f.recordReviewService("master migrate", binDir, env, filepath.Join(binDir, "cdn-master"), []string{"migrate", "--conf", masterConfig})
	f.recordReviewService("master task", binDir, env, filepath.Join(binDir, "cdn-master"), []string{"task", "--conf", masterConfig})
	cache := redis.NewClient(&redis.Options{Addr: deps.RedisAddress})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	var captcha struct {
		ID string `json:"captchaId"`
	}
	client := f.masterHTTPClient(5 * time.Second)
	t.Cleanup(client.CloseIdleConnections)
	status, err := masterJSON(ctx, client, http.MethodGet, "https://localhost:7852/api/admin/v1/captcha", nil, nil, &captcha)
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
		"apiURL": "https://localhost:7852", "sseURL": "https://localhost:7852/events", "licenseURL": "https://127.0.0.1:7855/",
		"masterTLSURL": "https://localhost:7852/", "masterHTTPURL": "http://localhost:7853/", "masterCommunicationURL": "https://127.0.0.1:7854/",
		"masterCAFile": filepath.Join(ui, "test-only-browser-ca.pem"), "binaryDirectory": binDir,
	}
	m406WritePrivateJSON(t, filepath.Join(ui, "runtime.json"), runtime)
	m406WritePrivateJSON(t, filepath.Join(ui, "reuse.json"), map[string]any{
		"schema": 1, "runId": deps.RunID, "containers": []string{deps.PostgresContainer, deps.RedisContainer},
		"databases": []string{"cdn_go_m406_ui", "cdn_go_m406_license", "cdn_go_m406_tests"}, "services": f.reviewServices,
	})
	var metadata map[string]any
	raw, err = os.ReadFile(os.Getenv("CDN_M406_DEPENDENCIES"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &metadata))
	clear(raw)
	metadata["keyFile"] = filepath.Join(ui, "master-test-only-keys.json")
	m406WritePrivateJSON(t, os.Getenv("CDN_M406_DEPENDENCIES"), metadata)
	t.Log("M4-06 fresh UI identities, TLS, real initial-password/activation and private runtime metadata ready; child processes stop on test cleanup")
}

func m406WritePrivateJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(raw, '\n'), 0600))
	clear(raw)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func m406LicenseEnvironment(t *testing.T, f *fixture, deps m406BrowserDependencies, env []string) []string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	defer clear(key)
	keys := filepath.Join(f.temp, "license-test-only-keys.json")
	m406WritePrivateJSON(t, keys, map[string]any{"active": "test-only", "keys": map[string][]byte{"test-only": key}})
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

func m406FixedPorts(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "  http_address:"):
			lines[i] = `  http_address: "127.0.0.1:7853"`
		case strings.HasPrefix(line, "    address:"):
			lines[i] = `    address: "127.0.0.1:7854"`
		}
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600))
}

func m406BrowserActors(ctx context.Context, db *pgx.Conn) (err error) {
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
		{"m406-viewer", "ADMIN", "cdn_viewer"}, {"m406-finance", "ADMIN", "cdn_finance"},
		{"m406-operator", "ADMIN", "cdn_operator"}, {"m406-customer", "CUSTOMER", "cdn_customer"},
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
			return fmt.Errorf("missing TEST ONLY M4-06 actor role")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO cdn_account_security(user_id,must_change_password,version,created_at,updated_at) VALUES($1,false,1,now(),now())`, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func m406Activate(ctx context.Context, f *fixture, masterDSN, licenseDSN string) (err error) {
	db, err := pgx.Connect(ctx, licenseDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(context.Background())) }()
	var customer, template, license uint64
	if err = db.QueryRow(ctx, "INSERT INTO lic_customers(name,notes,revision,created_at,updated_at) VALUES('TEST ONLY M4-06 customer','',1,now(),now()) RETURNING id").Scan(&customer); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_templates(name,duration_days,node_limit,grace_days,offline_lease_hours,features,enabled,revision,created_at,updated_at) VALUES('TEST ONLY M4-06 template',30,100,7,72,'[]',true,1,now(),now()) RETURNING id").Scan(&template); err != nil {
		return err
	}
	if err = db.QueryRow(ctx, "INSERT INTO lic_licenses(status,duration_days,node_limit,grace_days,offline_lease_hours,features,binding_generation,customer_id,template_id,revision,created_at,updated_at) VALUES('ACTIVE',30,100,7,72,'[]',0,$1,$2,1,now(),now()) RETURNING id", customer, template).Scan(&license); err != nil {
		return err
	}
	activation := "TESTONLYM406TESTONLYM406" // Clearly fake; accepted only by this local TEST ONLY center.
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
	remote, err := licenseclient.New("https://127.0.0.1:7855", 5*time.Second, f.masterLicenseKey.Public().(ed25519.PublicKey), transport, false)
	if err != nil {
		return err
	}
	defer remote.Close()
	signed, err := remote.Activate(ctx, &licenseV1.ActivateRequest{ActivationCode: activation, DeploymentId: deployment, MachineCode: machine, MasterVersion: "1.0.0", InstanceCredential: base64.RawURLEncoding.EncodeToString(credential)})
	if err != nil {
		return fmt.Errorf("activate TEST ONLY M4-06 master: %w", err)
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

func m406MasterTLS(t *testing.T, directory string) testtls.Material {
	t.Helper()
	require.NoError(t, os.MkdirAll(directory, 0700))
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M406 temporary CA"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(365 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	ca, err = x509.ParseCertificate(caDER)
	require.NoError(t, err)
	seed := sha256.Sum256([]byte("TEST ONLY M2-08 disposable TLS leaf"))
	leafKey, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), seed[:])
	require.NoError(t, err)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "TEST ONLY M406 local server"}, DNSNames: []string{"localhost", "admin.cdn.test", "user.cdn.test", "foreign.cdn.test", "m406-master.test"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(7 * 24 * time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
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

// M4-06: explicit TEST ONLY inventory for control-plane pages, not registered
// remote machines or official M6 sites. Runtime nodes are separate real fixtures.
func m406SeedNodes(t *testing.T, ctx context.Context, db *pgx.Conn) map[string]any {
	t.Helper()
	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	defer func() {
		rollback := tx.Rollback(context.Background())
		require.True(t, rollback == nil || errors.Is(rollback, pgx.ErrTxClosed))
	}()
	var local, overseas uint64
	require.NoError(t, tx.QueryRow(ctx, `INSERT INTO cdn_area(name,enabled,is_overseas,l2_probe_port,sort,revision,created_at,updated_at) VALUES('FAKE_M406_LOCAL',true,false,80,0,1,now(),now()) RETURNING id`).Scan(&local))
	require.NoError(t, tx.QueryRow(ctx, `INSERT INTO cdn_area(name,enabled,is_overseas,l2_probe_port,sort,revision,created_at,updated_at) VALUES('FAKE_M406_OVERSEAS',true,true,18080,0,1,now(),now()) RETURNING id`).Scan(&overseas))
	const l1 uint64 = 9007199254740993
	_, err = tx.Exec(ctx, `INSERT INTO cdn_node(id,name,area_id,main_ip,type,status,labels,created_at,updated_at) VALUES($1,'FAKE_M406_L1_BIGID',$2,'192.0.2.11','L1','ENABLED','["Asia","ssd"]',now(),now())`, l1, overseas)
	require.NoError(t, err)
	nodes := map[string]string{"l1": strconv.FormatUint(l1, 10)}
	for _, input := range []struct {
		key, name, ip, status string
		area                  uint64
	}{
		{"l2Local", "FAKE_M406_L2_LOCAL", "192.0.2.21", "ENABLED", local},
		{"l2Overseas", "FAKE_M406_L2_OVERSEAS", "192.0.2.31", "ENABLED", overseas},
		{"l2Disabled", "FAKE_M406_L2_DISABLED", "192.0.2.41", "DISABLED", local},
	} {
		var id uint64
		require.NoError(t, tx.QueryRow(ctx, `INSERT INTO cdn_node(name,area_id,main_ip,type,status,labels,created_at,updated_at) VALUES($1,$2,$3,'L2',$4,'[]',now(),now()) RETURNING id`, input.name, input.area, input.ip, input.status).Scan(&id))
		nodes[input.key] = strconv.FormatUint(id, 10)
	}
	for _, input := range []struct {
		node, ip string
		enabled  bool
	}{
		{nodes["l1"], "192.0.2.12", true}, {nodes["l1"], "192.0.2.13", false}, {nodes["l2Local"], "192.0.2.22", true},
	} {
		_, err = tx.Exec(ctx, `INSERT INTO cdn_node_ip(node_id,ip,enabled,created_at,updated_at) VALUES($1,$2,$3,now(),now())`, input.node, input.ip, input.enabled)
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit(ctx))
	return map[string]any{"areas": map[string]string{"local": strconv.FormatUint(local, 10), "overseas": strconv.FormatUint(overseas, 10)}, "nodes": nodes, "evidence": "explicit fake control-plane inventory only; no official M6 websites"}
}
