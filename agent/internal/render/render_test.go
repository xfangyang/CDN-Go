package render

import (
	"bytes"
	"cdn-go/pkg/configbundle"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
)

// M3-04 / U-042: exact minimum listeners and defaults, closed future domains and private outputs.
func TestM304MinimumRenderingAndInjectionGuards(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, "rendered")
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "openresty")}
	b := configbundle.Empty(configbundle.Node{ID: "1", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	m := configbundle.Metadata{NodeID: 1, Version: 1, Schema: 1, SHA256: strings.Repeat("a", 64)}
	p, err := r.Render(dir, b, m)
	if err != nil {
		t.Fatal(err)
	}
	if p.HTTP != "127.0.0.1:80" || p.HTTPS != "127.0.0.1:443" {
		t.Fatal("empty node listener defaults changed", p)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"worker_processes auto;", "worker_rlimit_nofile 65536;", "worker_shutdown_timeout 30s;", "worker_connections 4096;", "lua_shared_dict cdn_policy 16777216;", dir + "/policy/config.json"} {
		if !strings.Contains(string(raw), want) {
			t.Fatal("missing confirmed minimum directive", want)
		}
	}
	if strings.Count(string(raw), r.RuntimeHome+"/lualib/?.lua") != 2 || strings.Count(string(raw), r.RuntimeHome+"/lualib/?.so") != 2 {
		t.Fatal("HTTP and Stream must both resolve the relocated runtime libraries")
	}
	for _, part := range []string{"sites", "streams", "certs"} {
		items, err := os.ReadDir(filepath.Join(dir, "conf", part))
		if err != nil || len(items) != 0 {
			t.Fatal("empty production bundle emitted fake business data", part, err)
		}
	}
	for _, bad := range []string{"/tmp/bad';user root;", "/tmp/../bad", "/"} {
		r.EdgeRoot = bad
		if _, err = r.Render(dir, b, m); err == nil {
			t.Fatal("path injection accepted")
		}
	}
	r.EdgeRoot = filepath.Join(work, "edge")
	m.SHA256 = "';error('TEST ONLY')"
	if _, err = r.Render(dir, b, m); err == nil {
		t.Fatal("untrusted digest entered Lua")
	}
	m.SHA256 = strings.Repeat("a", 64)
	r.HTTPListen = "0.0.0.0:80; return 200"
	if _, err = r.Render(dir, b, m); err == nil {
		t.Fatal("listener injection accepted")
	}
}

// U-043: runtime capacity and phase hooks are shared across protocols, never fake production sites.
func TestM305LoggingAndPhaseRendering(t *testing.T) {
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	b := configbundle.Empty(configbundle.Node{ID: "1", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	b.ErrorPages = map[string]string{"403": "<p>' TEST ONLY html; {{request_id}} </p>"}
	_, err := r.Render(filepath.Join(work, "render"), b, configbundle.Metadata{NodeID: 1, Version: 1, Schema: 1, SHA256: strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(work, "render/conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"cdn_metering 33554432;", "cdn_stream_metering 33554432;", "cdn_conn 4194304;", "cdn_health 1m;", "cdn_stream_conn 4194304;", "init_worker_by_lua_block", "header_filter_by_lua_block", "log_by_lua_block"} {
		if !strings.Contains(string(raw), value) {
			t.Fatal("phase/zone absent", value)
		}
	}
	for _, part := range []string{"http-access.conf", "stream-preread.conf"} {
		if _, err := os.Stat(filepath.Join(work, "render/conf/hooks", part)); err != nil {
			t.Fatal(err)
		}
	}
	raw, err = os.ReadFile(filepath.Join(work, "render/conf/http-logging.conf"))
	if err != nil {
		t.Fatal(err)
	}
	// Eight access formats and the WAF line of M8.
	if strings.Count(string(raw), "escape=json") != 9 || strings.Count(string(raw), "access_log ") != 9 {
		t.Fatal("conditional native JSON formats missing")
	}
	if !strings.Contains(string(raw), "waf.json' cdn_waf if=$cdn_waf_log;") {
		t.Fatal("the WAF log is not written")
	}
	if strings.Contains(string(raw), "TEST ONLY html") {
		t.Fatal("HTML interpreted as nginx configuration")
	}
}

// S8: stock Ubuntu ships /var/log as root:syslog 0775; world-writable and user-owned group-writable stay unsafe.
func TestS8SafeDirectoryModeAcceptsSystemGroupWritable(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct {
		mode os.FileMode
		want bool
	}{"private": {0o700, true}, "group readable": {0o755, true}, "world writable": {0o777, false}, "group writable current user": {0o775, os.Geteuid() == 0 && os.Getgid() < 1000}} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-"))
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, tc.mode); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := safeDirectoryMode(info); got != tc.want {
			t.Fatalf("%s: got %v want %v", name, got, tc.want)
		}
	}
}

// S8: the Edge prefix is root-only (0700), so a worker (nobody) cannot reach
// <prefix>/proxy_temp; proxy and body temp files must live in the cache directory.
func TestS8WorkerTempPathsLiveInCacheDirectory(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, "rendered")
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "openresty")}
	b := configbundle.Empty(configbundle.Node{ID: "1", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.40"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 1, Version: 1, Schema: 1, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "conf/nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	cache := regexp.MustCompile(`proxy_cache_path '([^']+)'`).FindStringSubmatch(string(raw))
	if cache == nil {
		t.Fatal("no proxy_cache_path")
	}
	for _, want := range []string{"proxy_temp_path '" + cache[1] + "/proxy_temp';", "client_body_temp_path '" + cache[1] + "/client_body_temp';"} {
		if !strings.Contains(string(raw), want) {
			t.Fatal("missing worker-accessible temp path", want)
		}
	}
}

// M7-02 真机缺陷：Agent 服务带 UMask=0077，建出的日志目录成了 0700，OpenResty 工作进程（nobody）
// 进不去，重开日志失败。目录必须不受 umask 影响，并修复旧版本留下的 0700。
// Real-machine defect: under UMask=0077 the log directory became 0700 and workers could not reopen logs.
func TestM702LogDirectoryReachableByWorkersUnderRestrictiveUmask(t *testing.T) {
	base, err := os.MkdirTemp(".", "logdir-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	abs, err := filepath.Abs(base)
	if err != nil {
		t.Fatal(err)
	}
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)

	leaf := filepath.Join(abs, "var", "log", "cdn-go")
	if err = EnsureLogDirectory(leaf); err != nil {
		if strings.Contains(err.Error(), "UNSAFE") {
			t.Skip("an ancestor of the working directory is group/world writable in this environment")
		}
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(abs, "var"), filepath.Join(abs, "var", "log"), leaf} {
		info, e := os.Stat(dir)
		if e != nil {
			t.Fatal(e)
		}
		if info.Mode().Perm()&0o001 == 0 {
			t.Fatalf("%s is %o: a worker running as another user cannot enter it", dir, info.Mode().Perm())
		}
	}

	// A leaf left at 0700 by an earlier version is repaired on the next run (root-owned only).
	if os.Geteuid() == 0 {
		if err = os.Chmod(leaf, 0o700); err != nil {
			t.Fatal(err)
		}
		if err = EnsureLogDirectory(leaf); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(leaf); info.Mode().Perm()&0o001 == 0 {
			t.Fatalf("leaf not repaired: %o", info.Mode().Perm())
		}
	}
}

// M7-02: new cache parents are traversable under UMask=0077; only the cache leaf stays private.
func TestM702CacheParentsTraversableUnderRestrictiveUmask(t *testing.T) {
	base, err := os.MkdirTemp(".", "cachedir-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	abs, err := filepath.Abs(base)
	if err != nil {
		t.Fatal(err)
	}
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	leaf := filepath.Join(abs, "var", "cache", "cdn-go")
	if err = EnsureCacheDirectory(leaf); err != nil {
		if strings.Contains(err.Error(), "UNSAFE") {
			t.Skip("an ancestor of the working directory is group/world writable in this environment")
		}
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(abs, "var"), filepath.Join(abs, "var", "cache")} {
		if info, e := os.Stat(dir); e != nil || info.Mode().Perm()&0o001 == 0 {
			t.Fatalf("%s must be traversable by workers (err=%v)", dir, e)
		}
	}
	if info, e := os.Stat(leaf); e != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("cache leaf must stay private: %v %v", info, e)
	}
}

// M7-02 真机缺陷：题库与 ACME 令牌放在 nginx 缓存目录里，会被缓存加载进程当作无效缓存项删除。
// 它们必须在缓存目录之外，旧目录在升级后被清理。
// Real-machine defect: the pool and ACME tokens must live outside proxy_cache_path.
func TestM702WorkerDataLivesOutsideCacheDirectoryAndLegacyIsRemoved(t *testing.T) {
	base, err := os.MkdirTemp(".", "workerdata-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	abs, err := filepath.Abs(base)
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(abs, "cdn-go")
	data := WorkerDataDirectory(cache)
	if strings.HasPrefix(data+"/", cache+"/") {
		t.Fatalf("%s is inside the cache directory %s", data, cache)
	}
	for _, legacy := range []string{"cc/SLIDE", "acme"} {
		if err = os.MkdirAll(filepath.Join(cache, legacy), 0o755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(cache, legacy, "0123456789abcdef.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	if err = EnsureWorkerDataDirectory(cache); err != nil {
		if strings.Contains(err.Error(), "UNSAFE") {
			t.Skip("an ancestor of the working directory is group/world writable in this environment")
		}
		t.Fatal(err)
	}
	if info, e := os.Stat(data); e != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("worker data directory must be 0755 under UMask=0077: %v %v", info, e)
	}
	for _, legacy := range []string{"cc", "acme"} {
		if _, e := os.Lstat(filepath.Join(cache, legacy)); !os.IsNotExist(e) {
			t.Fatalf("legacy %s directory still inside the cache directory (err=%v)", legacy, e)
		}
	}
	// Repeating is harmless.
	if err = EnsureWorkerDataDirectory(cache); err != nil {
		t.Fatal(err)
	}
}
