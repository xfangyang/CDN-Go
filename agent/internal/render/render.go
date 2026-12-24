package render

import (
	"bytes"
	"cdn-go/agent/internal/assets"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"
	"cdn-go/pkg/nginxsetting"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"text/template"
)

// Plan describes actual listeners, not a separate public health endpoint.
type Plan struct {
	Version  uint64 `json:"version"`
	SHA256   string `json:"sha256"`
	HTTPPage string `json:"http_page"`
	HTTP     string `json:"http"`
	HTTPS    string `json:"https"`
}

type Renderer struct {
	EdgeRoot, RuntimeHome string
	// GeoRoot is the Agent's directory, which keeps the region database under geo/ (§15); empty
	// means the edge root.
	GeoRoot string
	// Slice says the OpenResty was built with the slice module. Without it sliced
	// cache rules fetch whole files. / R-SITE-06
	Slice bool
	// Listen addresses are an in-process fixture seam; production always uses 80/443.
	HTTPListen, HTTPSListen string
}
type templateData struct {
	Directory, EdgeRoot, RuntimeHome, Version, SHA256, WorkerUser, WorkerGroup, HTTPListen, HTTPSListen string
	Settings                                                                                            nginxsetting.Settings
	HTTPVariables, StreamVariables                                                                      []string
	LogFormats                                                                                          []logFormat
	StreamLog, WAFLog, GeoDB                                                                            string
	L2Enabled                                                                                           bool
	// TLSGuard turns on the handshake limit (防 TLS 握手攻击) of the firewall settings. / M7-04
	TLSGuard bool
}

var accountName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*\$?$`)

func safePath(path string) bool { return nginxsetting.ValidDirectory(path) }

func (r Renderer) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (Plan, error) {
	if b.Validate() != nil || m.NodeID == 0 || m.Version == 0 || m.Version > 1<<63-1 || m.Schema != b.SchemaVersion || !configbundle.ValidSHA(m.SHA256) || strconv.FormatUint(m.NodeID, 10) != b.Node.ID {
		return Plan{}, configbundle.ErrInvalid
	}
	s, err := nginxsetting.Resolve(b.Nginx)
	if err != nil || !safePath(dir) || !safePath(r.EdgeRoot) || !safePath(r.RuntimeHome) {
		return Plan{}, fmt.Errorf("CONFIG_RENDER_PATH_INVALID")
	}
	httpListen, httpsListen := r.HTTPListen, r.HTTPSListen
	if httpListen == "" {
		httpListen = "0.0.0.0:80"
	}
	if httpsListen == "" {
		httpsListen = "0.0.0.0:443"
	}
	for _, address := range []string{httpListen, httpsListen} {
		host, port, e := net.SplitHostPort(address)
		n, pe := strconv.Atoi(port)
		if e != nil || pe != nil || n < 1 || n > 65535 || net.ParseIP(host) == nil {
			return Plan{}, fmt.Errorf("CONFIG_LISTENER_INVALID")
		}
	}
	data := templateData{Directory: dir, EdgeRoot: r.EdgeRoot, RuntimeHome: r.RuntimeHome, Version: strconv.FormatUint(m.Version, 10), SHA256: m.SHA256, HTTPListen: httpListen, HTTPSListen: httpsListen, Settings: s}
	data.L2Enabled = b.SchemaVersion == configbundle.L2SchemaVersion
	data.TLSGuard = tlsGuard(b)
	data.HTTPVariables, data.StreamVariables, data.LogFormats, data.StreamLog = logging()
	data.WAFLog = wafLog
	if data.GeoDB, err = r.ensureGeo(); err != nil {
		return Plan{}, err
	}
	if os.Geteuid() == 0 {
		u, e := user.Lookup("nobody")
		if e != nil {
			return Plan{}, fmt.Errorf("CONFIG_WORKER_ACCOUNT_UNAVAILABLE")
		}
		g, e := user.LookupGroupId(u.Gid)
		if e != nil || !accountName.MatchString(u.Username) || !accountName.MatchString(g.Name) {
			return Plan{}, fmt.Errorf("CONFIG_WORKER_ACCOUNT_UNAVAILABLE")
		}
		data.WorkerUser, data.WorkerGroup = u.Username, g.Name
	}
	for _, part := range []string{"", "conf", "conf/hooks", "conf/sites", "conf/streams", "conf/certs", "lua", "lua/cdn", "policy", "pages", "logs"} {
		if err = state.PrivateDirectory(filepath.Join(dir, part)); err != nil {
			return Plan{}, err
		}
	}
	for _, name := range []string{"nginx.conf", "default-http.conf", "default-https.conf", "http-logging.conf", "stream-logging.conf", "site.conf", "stream.conf"} {
		t, e := template.New(name).Funcs(template.FuncMap{"on": func(v bool) string {
			if v {
				return "on"
			}
			return "off"
		}, "join": func(v []any) string {
			parts := []string{}
			for _, p := range v {
				parts = append(parts, p.(string))
			}
			return strings.Join(parts, " ")
		}}).Option("missingkey=error").Parse(assets.Files["templates/"+name+".tmpl"])
		if e != nil {
			return Plan{}, e
		}
		var raw bytes.Buffer
		if e = t.Execute(&raw, data); e != nil {
			return Plan{}, e
		}
		target := filepath.Join(dir, "conf", name)
		if name == "site.conf" {
			target = filepath.Join(dir, "conf/hooks/http-access.conf")
		}
		if name == "stream.conf" {
			target = filepath.Join(dir, "conf/hooks/stream-preread.conf")
		}
		if e = state.AtomicWrite(target, raw.Bytes()); e != nil {
			return Plan{}, e
		}
	}
	for name, value := range assets.Files {
		if !strings.HasPrefix(name, "lua/") && !strings.HasPrefix(name, "pages/") {
			continue
		}
		if err = state.AtomicWrite(filepath.Join(dir, name), []byte(value)); err != nil {
			return Plan{}, err
		}
	}
	if err = r.renderL2(dir, b, data); err != nil {
		return Plan{}, err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return Plan{}, err
	}
	defer clear(raw)
	if err = state.AtomicWrite(filepath.Join(dir, "policy/config.json"), raw); err != nil {
		return Plan{}, err
	}
	page := b.ErrorPages["domain_not_configured"]
	if page == "" {
		page = assets.Files["pages/domain-not-configured.html"]
	}
	return Plan{HTTPPage: page, Version: m.Version, SHA256: m.SHA256, HTTP: loopback(httpListen), HTTPS: loopback(httpsListen)}, nil
}

func loopback(address string) string {
	host, port, _ := net.SplitHostPort(address)
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// safeDirectoryMode accepts a directory nobody but root-controlled principals can write.
// World-writable is never accepted. Group-writable is accepted only when root owns the
// directory and the group is a system group (gid < 1000), because stock Ubuntu ships
// /var/log as root:syslog 0775; a user-created group-writable directory stays rejected.
func safeDirectoryMode(info os.FileInfo) bool {
	perm := info.Mode().Perm()
	if perm&0002 != 0 {
		return false
	}
	if perm&0020 == 0 {
		return true
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == 0 && stat.Gid < 1000
}

// EnsureLogDirectory rejects symlinks at every component and unsafe log destinations.
// 日志位于不可切换的目录，不随版本清理，也不允许链接到秘密文件。
func EnsureLogDirectory(path string) error {
	if !safePath(path) {
		return fmt.Errorf("CONFIG_LOG_DIRECTORY_INVALID")
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := "/"
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err = os.Mkdir(current, 0711); err != nil {
				return err
			}
			// The Agent service runs with UMask=0077, which turns 0711 into 0700; the OpenResty
			// workers (another user) must still be able to enter the directory to reopen their logs.
			if err = os.Chmod(current, 0711); err != nil {
				return err
			}
			info, err = os.Lstat(current)
			if err == nil {
				if e := ownership.Record(current, true, true); e != nil {
					return e
				}
			}
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !safeDirectoryMode(info) {
			return fmt.Errorf("CONFIG_LOG_DIRECTORY_UNSAFE")
		}
		// 早期版本在 UMask=0077 下建出 0700 的日志目录，worker 进不去；只修复 root 自己的最终目录。
		// Repairs the 0700 leaf an earlier version created under UMask=0077 (root-owned leaf only).
		if current == path && info.Mode().Perm()&0001 == 0 {
			if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid == 0 {
				if err = os.Chmod(current, 0711); err != nil {
					return err
				}
			}
		}
	}
	for _, name := range []string{"error.log", "access.json", "stream.json", "waf.json"} {
		file := filepath.Join(path, name)
		if info, err := os.Lstat(file); err == nil {
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
				return fmt.Errorf("CONFIG_LOG_FILE_UNSAFE")
			}
		} else if errors.Is(err, os.ErrNotExist) {
			f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			if e = f.Close(); e != nil {
				return e
			}
			if e = ownership.Record(file, false, true); e != nil {
				return e
			}
		} else {
			return err
		}
	}
	return nil
}

// EnsureCacheDirectory keeps persistent cache outside version cleanup and rejects links. / U-047.
func EnsureCacheDirectory(path string) error {
	if !safePath(path) {
		return fmt.Errorf("CONFIG_CACHE_DIRECTORY_INVALID")
	}
	current := "/"
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if errors.Is(e, os.ErrNotExist) {
			// Workers must traverse newly created parents; only the cache leaf is private.
			mode := os.FileMode(0755)
			if current == path {
				mode = 0700
			}
			if e = os.Mkdir(current, mode); e != nil {
				return e
			}
			// UMask=0077 would otherwise leave a new parent at 0700 and workers could not reach the leaf.
			if e = os.Chmod(current, mode); e != nil {
				return e
			}
			if current == path && os.Geteuid() == 0 {
				u, e := user.Lookup("nobody")
				if e != nil {
					return e
				}
				uid, e := strconv.Atoi(u.Uid)
				if e != nil {
					return e
				}
				gid, e := strconv.Atoi(u.Gid)
				if e != nil {
					return e
				}
				if e = os.Chown(current, uid, gid); e != nil {
					return e
				}
			}
			info, e = os.Lstat(current)
			if e == nil {
				if err := ownership.Record(current, true, true); err != nil {
					return err
				}
			}
		}
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !safeDirectoryMode(info) {
			return fmt.Errorf("CONFIG_CACHE_DIRECTORY_UNSAFE")
		}
	}
	return nil
}

// WorkerDataDirectory is where the Agent leaves files that OpenResty workers only read: the image
// challenge pool (cc/) and the HTTP-01 tokens (acme/). It is a sibling of the cache directory, never
// inside it: nginx's cache loader treats every file under proxy_cache_path as a cache entry and
// unlinks the ones that do not look like one (real-machine defect, M7-02).
// 这些文件不能放在 nginx 缓存目录里，否则缓存加载进程会把它们当成无效缓存项删除。
func WorkerDataDirectory(cacheDir string) string { return cacheDir + "-data" }

// EnsureWorkerDataDirectory creates the worker data directory (0755, readable by workers) and removes
// the pool and token directories earlier versions kept inside the cache directory.
func EnsureWorkerDataDirectory(cacheDir string) error {
	path := WorkerDataDirectory(cacheDir)
	if !safePath(path) {
		return fmt.Errorf("CONFIG_CACHE_DIRECTORY_INVALID")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err = os.Mkdir(path, 0755); err != nil {
			return err
		}
		// UMask=0077 would turn this into 0700.
		if err = os.Chmod(path, 0755); err != nil {
			return err
		}
		if info, err = os.Lstat(path); err == nil {
			err = ownership.Record(path, true, true)
		}
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !safeDirectoryMode(info) {
		return fmt.Errorf("CONFIG_CACHE_DIRECTORY_UNSAFE")
	}
	for _, legacy := range []string{"cc", "acme"} {
		old := filepath.Join(cacheDir, legacy)
		if fi, e := os.Lstat(old); e == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			if e = os.RemoveAll(old); e != nil {
				return e
			}
		}
	}
	return nil
}

// tlsGuard says whether the firewall settings ask for a handshake limit; only then does the
// ClientHello phase get installed, so a node without the setting renders exactly as before.
func tlsGuard(b configbundle.Bundle) bool {
	var cc firewallsetting.CC
	raw, ok := b.Firewall["cc"]
	return ok && json.Unmarshal(raw, &cc) == nil && cc.Enabled && cc.TLSHandshakeLimit > 0
}
