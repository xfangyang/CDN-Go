package nginxsetting

import (
	"encoding/json"
	"testing"
)

func layer(t *testing.T, raw string) map[string]json.RawMessage {
	t.Helper()
	var value map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// M3-04 / U-042: exact defaults, presence, clear-to-inherit, ranges and no text injection.
func TestM304MinimumSchemaAndInheritance(t *testing.T) {
	s, err := Resolve(layer(t, `{}`))
	if err != nil || s.WorkerProcesses != "auto" || s.WorkerConnections != 4096 || s.WorkerRlimitNofile != 65536 || s.WorkerShutdownTimeout != 30 || s.LogDir != "/var/log/cdn-go" || s.PolicyBytes != 16*MiB || s.MeteringBytes != 32*MiB || s.ConnectionBytes != 4*MiB {
		t.Fatal("confirmed defaults differ", s, err)
	}
	global := layer(t, `{"worker_processes":2,"worker_connections":65535,"worker_rlimit_nofile":1048576,"log_dir":"/var/log/edge-global","lua_shared_dicts":{"cdn_policy":1048576}}`)
	area := layer(t, `{"worker_processes":"auto","worker_connections":128,"lua_shared_dicts":{}}`)
	node := layer(t, `{"worker_shutdown_timeout":300,"log_dir":"/var/log/edge-node"}`)
	s, err = Resolve(global, area, node)
	if err != nil || s.WorkerProcesses != "auto" || s.WorkerConnections != 128 || s.PolicyBytes != MiB || s.LogDir != "/var/log/edge-node" || s.WorkerShutdownTimeout != 300 {
		t.Fatal("presence-aware merge differs", s, err)
	}
	delete(node, "log_dir")
	s, err = Resolve(global, area, node)
	if err != nil || s.LogDir != "/var/log/edge-global" {
		t.Fatal("cleared override did not inherit", s, err)
	}
	for _, raw := range []string{
		`{"worker_processes":1024,"worker_connections":65535,"worker_rlimit_nofile":65536,"worker_shutdown_timeout":1,"lua_shared_dicts":{"cdn_policy":268435456}}`,
		`{"worker_processes":1,"worker_connections":128,"worker_rlimit_nofile":1024}`,
	} {
		if _, err := Resolve(layer(t, raw)); err != nil {
			t.Fatal("valid boundary rejected", raw, err)
		}
	}
	for _, raw := range []string{
		`{"unknown":1}`, `{"worker_processes":"1"}`, `{"worker_processes":1025}`,
		`{"worker_connections":127}`, `{"worker_connections":65536}`, `{"worker_connections":1e3}`,
		`{"worker_connections":1024,"worker_rlimit_nofile":1024}`, `{"worker_rlimit_nofile":1048577}`,
		`{"worker_shutdown_timeout":301}`, `{"worker_shutdown_timeout":"30s"}`,
		`{"lua_shared_dicts":null}`, `{"lua_shared_dicts":{"cdn_policy":1048577}}`,
		`{"lua_shared_dicts":{"cdn_counter":1048576}}`, `{"lua_shared_dicts":{"cdn_policy":269484032}}`,
		`{"lua_shared_dicts":{"cdn_policy":1048576,"cdn_policy":2097152}}`,
	} {
		if _, err := Resolve(layer(t, raw)); err == nil {
			t.Fatal("invalid boundary accepted", raw)
		}
	}
	for _, key := range []string{"worker_processes", "worker_connections", "worker_rlimit_nofile", "worker_shutdown_timeout", "log_dir", "lua_shared_dicts"} {
		for _, invalid := range []string{`0`, `false`, `""`, `null`} {
			if _, err := Resolve(layer(t, `{"`+key+`":`+invalid+`}`)); err == nil {
				t.Fatal("invalid presence accepted", key, invalid)
			}
		}
	}
	for _, value := range []string{"/", "/var/log/", "/var//log", "/var/../log", "/var/./log", "/tmp/log;user root;", "/tmp/log\n", "/tmp/日志"} {
		raw, _ := json.Marshal(value)
		if _, err := Resolve(map[string]json.RawMessage{"log_dir": raw}); err == nil {
			t.Fatal("path injection/noncanonical path accepted", value)
		}
	}
}

// U-043: nested presence merges independently; all three zones are bounded and cannot silently disable.
func TestM305MeteringZoneSchema(t *testing.T) {
	s, err := Resolve(layer(t, `{"lua_shared_dicts":{"cdn_metering":268435456,"cdn_conn":1048576}}`), layer(t, `{"lua_shared_dicts":{"cdn_conn":8388608}}`))
	if err != nil || s.PolicyBytes != 16*MiB || s.MeteringBytes != 256*MiB || s.ConnectionBytes != 8*MiB {
		t.Fatal(s, err)
	}
	for _, key := range []string{"cdn_metering", "cdn_conn"} {
		for _, bad := range []string{`0`, `false`, `""`, `null`, `1048577`, `269484032`, `"1048576"`, `1e7`} {
			if _, err := Resolve(layer(t, `{"lua_shared_dicts":{"`+key+`":`+bad+`}}`)); err == nil {
				t.Fatal("invalid zone accepted", key, bad)
			}
		}
	}
}
