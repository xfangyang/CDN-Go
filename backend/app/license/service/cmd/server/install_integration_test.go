//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"

	"github.com/pquerna/otp/totp"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

// M1-09/R-AUTH-02/05/R-LIC-10：用安装器生成的文件启动真实进程；不是六系统 VM 验收。
// Real PostgreSQL/Redis, native production executable, installer configuration and trusted TLS.
func TestM109InstalledLicenseInitializationHTTPSAndRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	binary := filepath.Join(dir, "test-only-cdn-license")
	require.NoError(t, licenseTestCommand(ctx, nil, "go", "build", "-tags=production", "-o", binary, ".").Run())
	db, _, dsn, _ := licenseProcessPostgres(t, ctx)
	queue := licenseProcessQueue(t, ctx)
	redisURL, err := url.Parse(queue)
	require.NoError(t, err)
	cache := redis.NewClient(&redis.Options{Addr: redisURL.Host})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	cert, tlsKey, roots := installedLicenseTLS(t, dir)
	root := filepath.Join(dir, "installation")
	address := licenseTestAddress(t)
	repository, err := filepath.Abs("../../../../../..")
	require.NoError(t, err)
	// Only file staging is used on the developer host. Native package/systemd branches have fixture tests.
	prepare := `import importlib.util, os
from pathlib import Path
s = importlib.util.spec_from_file_location('installer', os.environ['TEST_ONLY_INSTALLER'])
m = importlib.util.module_from_spec(s)
s.loader.exec_module(m)
os.umask(0o077)
r = Path(os.environ['TEST_ONLY_ROOT'])
r.mkdir(mode=0o755)
os.chmod(r, 0o755)
m.prepare_runtime(r, Path(os.environ['TEST_ONLY_BINARY']), os.environ['TEST_ONLY_LISTEN'],
    Path(os.environ['TEST_ONLY_CERT']), Path(os.environ['TEST_ONLY_TLS_KEY']),
    os.environ['TEST_ONLY_DSN'], os.environ['TEST_ONLY_REDIS'], '', os.environ['TEST_ONLY_QUEUE'])
`
	env := append(licenseProcessEnvironment("", ""), "PYTHONDONTWRITEBYTECODE=1",
		"TEST_ONLY_INSTALLER="+filepath.Join(repository, "deploy/license/install.py"), "TEST_ONLY_ROOT="+root,
		"TEST_ONLY_BINARY="+binary, "TEST_ONLY_LISTEN="+address, "TEST_ONLY_CERT="+cert,
		"TEST_ONLY_TLS_KEY="+tlsKey, "TEST_ONLY_DSN="+dsn, "TEST_ONLY_REDIS="+redisURL.Host, "TEST_ONLY_QUEUE="+queue)
	require.NoError(t, licenseTestCommand(ctx, env, "python3", "-c", prepare).Run(), "stage the actual installer configuration")
	env = licenseProcessEnvironment("", "")
	raw, err := os.ReadFile(filepath.Join(root, "conf/license.env"))
	require.NoError(t, err)
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		name, value, ok := strings.Cut(line, "=")
		require.True(t, ok)
		decoded, decodeErr := strconv.Unquote(value)
		require.NoError(t, decodeErr)
		env = append(env, name+"="+decoded)
	}
	binary = filepath.Join(root, "bin/cdn-license")
	configuration := filepath.Join(root, "conf/license")
	initial := filepath.Join(root, "conf/license-keys/initial-license-admin.txt")
	// Initialization must not silently migrate or seed an incompatible/unmigrated database.
	require.Error(t, licenseTestCommand(ctx, env, binary, "initialize", "--conf", configuration).Run())
	_, err = os.Stat(initial)
	require.True(t, os.IsNotExist(err))
	require.NoError(t, licenseTestCommand(ctx, env, binary, "migrate", "--conf", configuration).Run())
	for range 2 {
		require.NoError(t, licenseTestCommand(ctx, env, binary, "initialize", "--conf", configuration).Run())
	}
	assertLicenseSchema(t, ctx, db, true)
	var accounts, roles int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM lic_accounts").Scan(&accounts))
	require.Equal(t, 1, accounts)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM lic_roles").Scan(&roles))
	require.Equal(t, 5, roles, "four seller roles and the isolated store customer role")
	password, err := os.ReadFile(initial)
	require.NoError(t, err)
	info, err := os.Stat(initial)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	keyFiles := []string{"license-data.json", "license-signing.pem", "license-release.pem"}
	before := make(map[string][]byte)
	for _, name := range keyFiles {
		before[name], err = os.ReadFile(filepath.Join(root, "conf/license-keys", name))
		require.NoError(t, err)
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}}
	t.Cleanup(client.CloseIdleConnections)
	origin := "https://" + address
	api := startLicenseTestProcess(t, ctx, env, binary, "api", "--conf", configuration)
	waitLicenseHealth(t, ctx, client, api, origin+"/healthz")
	send := func(method, path, token string, body any) (int, []byte) {
		t.Helper()
		var encoded []byte
		if body != nil {
			encoded, err = json.Marshal(body)
			require.NoError(t, err)
		}
		request, requestErr := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(encoded))
		require.NoError(t, requestErr)
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response, responseErr := client.Do(request)
		require.NoError(t, responseErr)
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		require.NoError(t, readErr)
		require.NoError(t, response.Body.Close())
		return response.StatusCode, raw
	}
	for _, path := range []string{"/", "/seller/login", "/account/login"} {
		status, page := send("GET", path, "", nil)
		require.Equal(t, 200, status)
		require.Contains(t, string(page), "<html")
	}
	login := func(pass string) (int, *pb.SellerLoginResponse) {
		t.Helper()
		status, raw := send("GET", "/license/admin/v1/auth/captcha", "", nil)
		require.Equal(t, 200, status)
		var cap pb.CaptchaResponse
		require.NoError(t, protojson.Unmarshal(raw, &cap))
		answer, cacheErr := cache.Get(ctx, "cdn-license:seller:captcha:"+cap.Id).Result()
		require.NoError(t, cacheErr)
		status, raw = send("POST", "/license/admin/v1/auth/login", "", map[string]string{"username": "admin", "password": pass, "captchaId": cap.Id, "captchaValue": answer})
		var result pb.SellerLoginResponse
		if status == 200 {
			require.NoError(t, protojson.Unmarshal(raw, &result))
		}
		return status, &result
	}
	status, challenge := login(strings.TrimSpace(string(password)))
	require.Equal(t, 200, status)
	require.True(t, challenge.MustChangePassword)
	require.True(t, challenge.Ticket != "" && challenge.EnrollmentUri != "" && challenge.AccessToken == "")
	status, _ = send("GET", "/license/admin/v1/overview", challenge.Ticket, nil)
	require.Equal(t, 401, status)
	enrollment, err := url.Parse(challenge.EnrollmentUri)
	require.NoError(t, err)
	code, err := totp.GenerateCode(enrollment.Query().Get("secret"), time.Now())
	require.NoError(t, err)
	status, _ = send("POST", "/license/admin/v1/auth/verify", "", map[string]string{"ticket": challenge.Ticket, "code": code})
	require.Equal(t, 400, status, "first login cannot omit the new password")
	status, raw = send("POST", "/license/admin/v1/auth/verify", "", map[string]string{"ticket": challenge.Ticket, "code": code, "newPassword": "TestOnly-M109-Changed2!"})
	require.Equal(t, 200, status)
	var session pb.SellerLoginResponse
	require.NoError(t, protojson.Unmarshal(raw, &session))
	require.True(t, session.AccessToken != "")
	api.stop(t)
	// Task must run while API owns the portal socket; it cannot start another portal listener.
	api = startLicenseTestProcess(t, ctx, env, binary, "api", "--conf", configuration)
	waitLicenseHealth(t, ctx, client, api, origin+"/healthz")
	worker := startLicenseTestProcess(t, ctx, env, binary, "task", "--conf", configuration)
	require.Eventually(t, func() bool {
		select {
		case <-worker.exited:
			return false
		default:
		}
		var count int
		queryErr := db.QueryRowContext(ctx, "SELECT count(*) FROM pg_stat_activity WHERE application_name=$1", licenseProcessApplication).Scan(&count)
		return queryErr == nil && count >= 2
	}, 10*time.Second, 100*time.Millisecond)
	status, _ = send("GET", "/license/admin/v1/auth/me", session.AccessToken, nil)
	require.Equal(t, 200, status, "server restart retains sessions and initialized data")
	status, _ = login(strings.TrimSpace(string(password)))
	require.Equal(t, 401, status, "initial password cannot be reused after the change")
	require.NoError(t, licenseTestCommand(ctx, env, binary, "initialize", "--conf", configuration).Run())
	for _, name := range keyFiles {
		after, readErr := os.ReadFile(filepath.Join(root, "conf/license-keys", name))
		require.NoError(t, readErr)
		require.True(t, bytes.Equal(before[name], after), "initialization must not rotate private materials")
	}
	worker.stop(t)
	api.stop(t)
}

func installedLicenseTLS(t *testing.T, dir string) (string, string, *x509.CertPool) {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	certificate := &x509.Certificate{SerialNumber: big.NewInt(109), Subject: pkix.Name{CommonName: "TEST ONLY M1-09"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, public, key)
	require.NoError(t, err)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	certPath, keyPath := filepath.Join(dir, "test-only-cert.pem"), filepath.Join(dir, "test-only-tls.pem")
	require.NoError(t, os.WriteFile(certPath, cert, 0600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey}), 0600))
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(cert))
	return certPath, keyPath, pool
}
