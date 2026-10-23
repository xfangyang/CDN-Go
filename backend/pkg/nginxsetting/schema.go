// Package nginxsetting is the shared U-042/U-043/U-047 schema. / R-CFG-01.
package nginxsetting

import (
	"bytes"
	"cdn-go/pkg/configvalue"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strings"
)

var ErrInvalid = errors.New("NGINX_SETTING_INVALID")

const MiB = 1024 * 1024
const Capability = "nginx-settings-v1"

type Settings struct {
	WorkerProcesses       string
	WorkerConnections     int
	WorkerRlimitNofile    int
	WorkerShutdownTimeout int
	LogDir                string
	PolicyBytes           int
	MeteringBytes         int
	ConnectionBytes       int
	Values                map[string]any
}

var directory = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

func ValidDirectory(value string) bool {
	return len(value) <= 4096 && value != "/" && directory.MatchString(value) && path.Clean(value) == value
}
func pathValue(b json.RawMessage) error {
	var s string
	if json.Unmarshal(b, &s) != nil || !ValidDirectory(s) {
		return ErrInvalid
	}
	return nil
}
func power2(b json.RawMessage) error {
	n, e := configvalue.Number(b, 1, 1<<40)
	if e != nil || n&(n-1) != 0 {
		return ErrInvalid
	}
	return nil
}
func pattern(pattern string) func(json.RawMessage) error {
	r := regexp.MustCompile(pattern)
	return func(b json.RawMessage) error {
		var s string
		if json.Unmarshal(b, &s) != nil || !r.MatchString(s) {
			return ErrInvalid
		}
		return nil
	}
}
func integer(path string, min, max, def, step int64) configvalue.Field {
	return configvalue.Field{Path: path, Kind: "integer", Min: min, Max: max, Step: step, Default: configvalue.Raw(def)}
}
func boolean(path string, def bool) configvalue.Field {
	return configvalue.Field{Path: path, Kind: "boolean", Default: configvalue.Raw(def)}
}
func text(path, def string, max int64, check func(json.RawMessage) error) configvalue.Field {
	return configvalue.Field{Path: path, Kind: "string", Default: configvalue.Raw(def), Max: max, Validate: check}
}
func version(path string) configvalue.Field {
	return configvalue.Field{Path: path, Kind: "enum", Default: configvalue.Raw("1.1"), Choices: []string{"1.0", "1.1"}}
}

// Fields supplies validation, defaults and UI metadata from a single definition. / M3-09.
var Fields = configvalue.Schema{
	{Path: "worker_processes", Kind: "worker", Default: configvalue.Raw("auto")},
	integer("worker_connections", 128, 65535, 4096, 0),
	integer("worker_rlimit_nofile", 1024, 1048576, 65536, 0),
	integer("worker_shutdown_timeout", 1, 300, 30, 0),
	text("log_dir", "/var/log/cdn-go", 4096, pathValue),
	integer("lua_shared_dicts.cdn_policy", MiB, 256*MiB, 16*MiB, MiB),
	integer("lua_shared_dicts.cdn_metering", MiB, 256*MiB, 32*MiB, MiB),
	integer("lua_shared_dicts.cdn_conn", MiB, 256*MiB, 4*MiB, MiB),
	integer("gzip_comp_level", 1, 9, 1, 0), version("gzip_http_version"), integer("gzip_min_length", 0, MiB, 20, 0), boolean("gzip_vary", false),
	boolean("origin_bind_ingress_ip", false), boolean("proxy_request_buffering", true), boolean("proxy_buffering", true),
	text("cache_dir", "/var/cache/cdn-go", 4096, pathValue), integer("proxy_cache_max_size", MiB, 1<<40, 10<<30, MiB),
	{Path: "proxy_cache_methods", Kind: "enum_array", Default: configvalue.Raw([]string{"GET", "HEAD"}), Choices: []string{"GET", "HEAD", "POST"}, Validate: func(b json.RawMessage) error {
		var a []string
		_ = json.Unmarshal(b, &a)
		hasGet, hasHead := false, false
		for _, v := range a {
			hasGet = hasGet || v == "GET"
			hasHead = hasHead || v == "HEAD"
		}
		if !hasGet || !hasHead {
			return ErrInvalid
		}
		return nil
	}},
	version("proxy_http_version"), integer("proxy_max_temp_file_size", 0, 1<<40, 1<<30, 0),
	{Path: "proxy_next_upstream", Kind: "enum_array", Default: configvalue.Raw([]string{"error", "timeout"}), Choices: []string{"error", "timeout", "invalid_header", "http_500", "http_502", "http_503", "http_504", "http_403", "http_404", "http_429", "off"}, Validate: func(b json.RawMessage) error {
		var a []string
		_ = json.Unmarshal(b, &a)
		for _, v := range a {
			if v == "off" && len(a) != 1 {
				return ErrInvalid
			}
		}
		return nil
	}},
	integer("proxy_connect_timeout", 1, 75, 60, 0), integer("proxy_send_timeout", 1, 3600, 60, 0), integer("proxy_read_timeout", 1, 3600, 60, 0),
	integer("client_body_buffer_size", 1024, 16*MiB, 16384, 0), text("server_header", "cdn-go", 128, pattern(`^[A-Za-z0-9 ._/-]*$`)),
	integer("client_max_body_size", 1, 1<<30, MiB, 0), text("default_type", "application/octet-stream", 128, pattern(`^[A-Za-z0-9!#&^_.+-]+/[A-Za-z0-9!#&^_.+-]+$`)),
	integer("keepalive_requests", 1, 1000000, 1000, 0), integer("keepalive_timeout", 0, 3600, 75, 0), boolean("log_not_found", true), boolean("server_tokens", false),
	integer("large_client_header_buffers.count", 1, 128, 4, 0),
	{Path: "large_client_header_buffers.size_bytes", Kind: "integer", Min: 4096, Max: 65536, Default: configvalue.Raw(8192), Validate: power2},
	integer("server_names_hash_max_size", 512, 1048576, 512, 0),
	{Path: "server_names_hash_bucket_size", Kind: "integer", Min: 64, Max: 1024, Default: configvalue.Raw(128), Validate: power2},
	integer("stream.proxy_connect_timeout", 1, 75, 60, 0), integer("stream.proxy_timeout", 1, 86400, 600, 0),
}

// Resolve merges leaf presence; cross-field checks use the final effective values. / R-CFG-01.
func Resolve(layers ...map[string]json.RawMessage) (Settings, error) {
	values, _, e := Fields.Resolve(layers...)
	if e != nil {
		return Settings{}, ErrInvalid
	}
	flat, e := Fields.Flatten(values)
	if e != nil {
		return Settings{}, ErrInvalid
	}
	n := func(key string) int { v, _ := configvalue.Number(flat[key], 0, 1<<40); return int(v) }
	s := Settings{WorkerConnections: n("worker_connections"), WorkerRlimitNofile: n("worker_rlimit_nofile"), WorkerShutdownTimeout: n("worker_shutdown_timeout"), PolicyBytes: n("lua_shared_dicts.cdn_policy"), MeteringBytes: n("lua_shared_dicts.cdn_metering"), ConnectionBytes: n("lua_shared_dicts.cdn_conn")}
	s.WorkerProcesses = strings.Trim(string(flat["worker_processes"]), `"`)
	_ = json.Unmarshal(flat["log_dir"], &s.LogDir)
	raw, _ := json.Marshal(values)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	_ = decoder.Decode(&s.Values)
	if s.WorkerRlimitNofile <= s.WorkerConnections {
		return Settings{}, ErrInvalid
	}
	return s, nil
}
