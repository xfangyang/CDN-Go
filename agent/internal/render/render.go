package render

import (
	"bytes"
	"cdn-go/agent/internal/assets"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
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
	"text/template"
)

// Plan describes actual listeners, not a separate public health endpoint.
type Plan struct {
	Version uint64 `json:"version"`
	SHA256  string `json:"sha256"`
	HTTP    string `json:"http"`
	HTTPS   string `json:"https"`
}

type Renderer struct {
	EdgeRoot, RuntimeHome string
	// Listen addresses are an in-process fixture seam; production always uses 80/443.
	HTTPListen, HTTPSListen string
}
type templateData struct {
	Directory, EdgeRoot, RuntimeHome, Version, SHA256, WorkerUser, WorkerGroup, HTTPListen, HTTPSListen string
	Settings                                                                                            nginxsetting.Settings
	HTTPVariables, StreamVariables                                                                      []string
	LogFormats                                                                                          []logFormat
	StreamLog                                                                                           string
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
	data.HTTPVariables, data.StreamVariables, data.LogFormats, data.StreamLog = logging()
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
		t, e := template.New(name).Option("missingkey=error").Parse(assets.Files["templates/"+name+".tmpl"])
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
	raw, err := json.Marshal(b)
	if err != nil {
		return Plan{}, err
	}
	defer clear(raw)
	if err = state.AtomicWrite(filepath.Join(dir, "policy/config.json"), raw); err != nil {
		return Plan{}, err
	}
	return Plan{Version: m.Version, SHA256: m.SHA256, HTTP: loopback(httpListen), HTTPS: loopback(httpsListen)}, nil
}

func loopback(address string) string {
	host, port, _ := net.SplitHostPort(address)
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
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
			if err = os.Mkdir(current, 0700); err != nil {
				return err
			}
			info, err = os.Lstat(current)
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
			return fmt.Errorf("CONFIG_LOG_DIRECTORY_UNSAFE")
		}
	}
	for _, name := range []string{"error.log", "access.json", "stream.json"} {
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
		} else {
			return err
		}
	}
	return nil
}
