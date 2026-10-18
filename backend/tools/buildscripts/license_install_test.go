package buildscripts

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	licenseadmin "cdn-go/api/gen/go/license/admin/service/v1"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/licenseproto"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-bootstrap/rpc"
	"google.golang.org/protobuf/types/known/emptypb"
)

// M1-09：Python 夹具失败必须传播到原始检查入口，不触碰宿主安装。
// The actual fixture gate must propagate failures instead of printing a false pass.
func TestM109InstallFixtureGateFailsClosed(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0755))
	content, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts/check-license-install.sh"))
	require.NoError(t, err)
	scriptFile(t, filepath.Join(root, "scripts/check-license-install.sh"), string(content))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "deploy/license"), 0755))
	scriptFile(t, filepath.Join(root, "deploy/license/install-license.sh"), "#!/bin/sh\nexit 91\n")
	mock := t.TempDir()
	scriptFile(t, filepath.Join(mock, "python3"), "#!/bin/sh\nexit 37\n")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", filepath.Join(root, "scripts/check-license-install.sh"), "--fixtures")
	cmd.Env = append(os.Environ(), "PATH="+mock+":"+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 37, exit.ExitCode())
	require.NotContains(t, string(output), "fixtures: passed")
}

type testOnlyPanicHealth struct{}

func (*testOnlyPanicHealth) Health(context.Context, *emptypb.Empty) (*licenseadmin.HealthResponse, error) {
	panic("TEST ONLY installer recovery probe")
}

// M1-09：生产安装配置保持原有恢复行为，业务 panic 必须成为 HTTP 500，不能断开连接。
// Exercise the generated HTTP handler with the actual installer middleware configuration.
func TestM109InstalledConfigurationRecoversHandlerPanic(t *testing.T) {
	template, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy/license/configs/license.yaml.in"))
	require.NoError(t, err)
	config := strings.NewReplacer("@LISTEN@", `"127.0.0.1:0"`, "@CERT@", `"/test-only-unused.pem"`, "@KEY@", `"/test-only-unused-key.pem"`).Replace(string(template))
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "license.yaml"), []byte(config), 0600))
	cfg, err := appconfig.Load(dir, "CDN_LICENSE")
	require.NoError(t, err)
	// This unit test isolates recovery; trusted production TLS is tested by the real process test.
	cfg.Server.Rest.Tls = nil
	server, err := rpc.CreateRestServer(cfg)
	require.NoError(t, err)
	licenseadmin.RegisterHealthServiceHTTPServer(server, &testOnlyPanicHealth{})
	probe := httptest.NewServer(server)
	t.Cleanup(probe.Close)
	response, err := probe.Client().Get(probe.URL + "/healthz")
	require.NoError(t, err, "a recovered handler returns a response rather than EOF")
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusInternalServerError, response.StatusCode)
}

// M1-09/M1-07：安装器确实验签 Go 发行协议，避免两边各自通过但无法互操作。
// A manifest signed in Go must verify in the independent OpenSSL installer.
func TestM109GoReleaseManifestVerifiesInInstaller(t *testing.T) {
	dir := t.TempDir()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	content := []byte("TEST ONLY inert package")
	hash := sha256.Sum256(content)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "test-only-package"), content, 0600))
	signed, err := licenseproto.SignRelease(licenseproto.ReleaseManifest{Schema: "v1", Version: "TEST-ONLY-M109",
		Channel: "trial", PublishedAt: "2026-10-16T00:00:00Z", MinimumUpgradeVersion: "0.0.0",
		Files: []licenseproto.ReleaseFile{{Name: "test-only-package", SHA256: hex.EncodeToString(hash[:]), Size: int64(len(content))}}}, key)
	require.NoError(t, err)
	raw, err := json.Marshal(signed)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
	der, err := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, err)
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	keyHash := sha256.Sum256(publicPEM)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "public.pem"), publicPEM, 0600))
	script := `import importlib.util, sys
from pathlib import Path
s = importlib.util.spec_from_file_location('installer', sys.argv[1])
m = importlib.util.module_from_spec(s)
s.loader.exec_module(m)
p = Path(sys.argv[2])
out = p / 'verified'
out.mkdir(mode=0o700)
m.verified_inputs(p, p / 'manifest.json', p / 'public.pem', sys.argv[3], 'TEST-ONLY-M109', out)
`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-c", script, filepath.Join(repoRoot(t), "deploy/license/install.py"), dir, hex.EncodeToString(keyHash[:]))
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
}

// M1-09：入口不执行来源不明的 shell 参数；原样交给受审计的相邻助手。
// Installer input remains argv data, never shell source.
func TestM109InstallerPassesArgumentsLiterally(t *testing.T) {
	dir := t.TempDir()
	content, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy/license/install-license.sh"))
	require.NoError(t, err)
	scriptFile(t, filepath.Join(dir, "install-license.sh"), string(content))
	mock := t.TempDir()
	scriptFile(t, filepath.Join(mock, "python3"), "#!/bin/sh\nprintf '%s\\n' \"$@\"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	arg := "TEST ONLY $(touch should-never-exist); `false`"
	cmd := exec.CommandContext(ctx, "sh", filepath.Join(dir, "install-license.sh"), "--url", arg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+mock+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(dir, "install.py"), "--url", arg}, strings.Split(strings.TrimSpace(string(out)), "\n"))
	_, err = os.Stat(filepath.Join(dir, "should-never-exist"))
	require.True(t, os.IsNotExist(err))
}
