package appconfig_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/config/file"
	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/spf13/cobra"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/pkg/appconfig"
)

// 明显的假值；断言前缀是因为 YAML 错误只回显值的开头。 / An obviously fake value; assert on its prefix because YAML errors echo only the start of a value.
const (
	fakeSecret       = "FAKE-SECRET-do-not-use-0000"
	fakeSecretPrefix = "FAKE-SEC"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureKratosLog(t *testing.T) *lockedBuffer {
	t.Helper()
	previous := klog.GetLogger()
	t.Cleanup(func() { klog.SetLogger(previous) })
	out := new(lockedBuffer)
	klog.SetLogger(klog.NewStdLogger(out))
	return out
}

func configDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type badConfig struct{ name, file, content string }

var badConfigCases = []badConfig{
	{"backup copy", "fixture.yaml.bak-front", "data:\n  database:\n    source: " + fakeSecret + "\n"},
	{"editor backup", "data.yaml~", "password: " + fakeSecret + "\n"},
	{"yaml alias", "broken.yaml", "password: *" + fakeSecret + "\n"},
	{"yaml scalar document", "broken.yaml", fakeSecret + "\n"},
	{"yaml duplicate key", "broken.yaml", fakeSecret + ": 1\n" + fakeSecret + ": 2\n"},
	{"json", "broken.json", `{"password": ` + fakeSecret},
	{"schema mismatch", "data.yaml", "data:\n  database:\n    maxIdleConnections: " + fakeSecret + "\n"},
	{"extensionless collision", "data", fakeSecret},
}

func assertNoSecret(t *testing.T, what, text string) {
	t.Helper()
	if strings.Contains(text, fakeSecretPrefix) {
		t.Errorf("%s leaks configuration content", what)
	}
}

func badDir(t *testing.T, name, content string) string {
	t.Helper()
	files := map[string]string{name: content}
	if name == "data" {
		// 同名键与无扩展名文件合并后在结构校验处失败。 / The extensionless file collides with a real key and fails schema decoding.
		files["auth.yaml"] = "data:\n  redis:\n    addr: 127.0.0.1:6379\n"
	}
	return configDir(t, files)
}

// TestRuntimeStartupNeverLogsConfigContent 覆盖安全红线：api/task 启动不得输出配置内容。 / Security rule: api/task startup never prints configuration content.
func TestRuntimeStartupNeverLogsConfigContent(t *testing.T) {
	// 服务注册的自定义结构只在运行时扫描。 / Custom service messages are scanned only at runtime.
	cases := append(slices.Clone(badConfigCases), badConfig{"custom message", "storage.yaml", "storage: " + fakeSecret + "\n"})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureKratosLog(t)
			dir := badDir(t, tc.file, tc.content)
			output := new(lockedBuffer)
			ctx := bootstrap.NewContext(context.Background(), &conf.AppInfo{Project: "cdn-go", AppId: "test"})
			ctx.RegisterCustomConfig("storage", &cdnConf.StorageConfig{})
			err := bootstrap.RunApp(ctx, func(*bootstrap.Context) (*kratos.App, func(), error) {
				t.Fatal("application must not be assembled with a bad configuration")
				return nil, nil, nil
			}, func(root *cobra.Command) {
				appconfig.RegisterRuntimeCommands(root, ctx)
				root.SetArgs([]string{"api", "--conf", dir})
				root.SetOut(output)
				root.SetErr(output)
			})
			if err == nil {
				t.Fatal("startup accepted a bad configuration directory")
			}
			if !strings.Contains(err.Error(), tc.file) {
				t.Errorf("error does not name the file %q", tc.file)
			}
			assertNoSecret(t, "error", err.Error())
			assertNoSecret(t, "command output", output.String())
			assertNoSecret(t, "log", logs.String())
		})
	}
}

// TestLoadNeverLogsConfigContent 覆盖迁移、初始化与密钥命令使用的加载入口。 / Covers the loader used by migrate, initialize and key commands.
func TestLoadNeverLogsConfigContent(t *testing.T) {
	for _, tc := range badConfigCases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureKratosLog(t)
			_, err := appconfig.Load(badDir(t, tc.file, tc.content), "CDN_TEST")
			if err == nil {
				t.Fatal("bad configuration accepted")
			}
			if !strings.Contains(err.Error(), tc.file) {
				t.Errorf("error does not name the file %q", tc.file)
			}
			assertNoSecret(t, "error", err.Error())
			assertNoSecret(t, "log", logs.String())
		})
	}
}

// TestRunningServiceNeverLogsConfigContent 覆盖运行中目录监听：备份与编辑器交换文件会被上游重新读取。 / The upstream watcher rereads backups and editor swap files while the service runs.
func TestRunningServiceNeverLogsConfigContent(t *testing.T) {
	captureKratosLog(t)
	logs := new(lockedBuffer)
	initApp := appconfig.GuardInitApp(func(*bootstrap.Context) (*kratos.App, func(), error) {
		// 与 kratos.New 一样，装配过程会替换全局日志器。 / Like kratos.New, assembly replaces the global logger.
		klog.SetLogger(klog.NewStdLogger(logs))
		return nil, func() {}, nil
	})
	if _, _, err := initApp(nil); err != nil {
		t.Fatal(err)
	}

	dir := configDir(t, map[string]string{"data.yaml": "data: {}\n"})
	provider := config.New(config.WithSource(file.NewSource(dir)))
	defer func() { _ = provider.Close() }()
	if err := provider.Load(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".data.yaml.swp", "data.yaml.bak"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("password: "+fakeSecret+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), "data.yaml.bak") {
		if time.Now().After(deadline) {
			t.Fatal("watcher did not report the unsupported file by name")
		}
		time.Sleep(10 * time.Millisecond)
	}
	assertNoSecret(t, "log", logs.String())

	klog.Error("unrelated message")
	if !strings.Contains(logs.String(), "unrelated message") {
		t.Fatal("guard dropped an unrelated log message")
	}
}

// TestShippedConfigDirectoriesPassCheck 防止预检误拒仓库自带配置。 / The preflight must accept the configuration shipped with each service.
func TestShippedConfigDirectoriesPassCheck(t *testing.T) {
	for _, service := range []string{"admin", "license"} {
		if _, err := appconfig.Load(filepath.Join("..", "..", "app", service, "service", "configs"), "CDN_TEST"); err != nil {
			t.Errorf("%s: %v", service, err)
		}
	}
}
