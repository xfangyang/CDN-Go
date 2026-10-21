// Package nginxsetting implements the U-042 minimum schema shared by the master and Agent.
package nginxsetting

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strconv"
)

var ErrInvalid = errors.New("NGINX_SETTING_INVALID")

const MiB = 1024 * 1024

type Settings struct {
	WorkerProcesses       string
	WorkerConnections     int
	WorkerRlimitNofile    int
	WorkerShutdownTimeout int
	LogDir                string
	PolicyBytes           int
}

var integer = regexp.MustCompile(`^[1-9][0-9]*$`)
var directory = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

func number(raw json.RawMessage, min, max int) (int, error) {
	if !integer.Match(raw) {
		return 0, ErrInvalid
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < min || n > max {
		return 0, ErrInvalid
	}
	return n, nil
}

// Resolve merges presence-aware layers from global to node; absent keys inherit.
// 清除覆盖由调用方删除该层键，不能用 null/0/false/空串代替。 / U-042。
func Resolve(layers ...map[string]json.RawMessage) (Settings, error) {
	s := Settings{WorkerProcesses: "auto", WorkerConnections: 4096, WorkerRlimitNofile: 65536, WorkerShutdownTimeout: 30, LogDir: "/var/log/cdn-go", PolicyBytes: 16 * MiB}
	for _, layer := range layers {
		for key, raw := range layer {
			var err error
			switch key {
			case "worker_processes":
				if string(raw) == `"auto"` {
					s.WorkerProcesses = "auto"
				} else {
					var n int
					n, err = number(raw, 1, 1024)
					s.WorkerProcesses = strconv.Itoa(n)
				}
			case "worker_connections":
				s.WorkerConnections, err = number(raw, 128, 65535)
			case "worker_rlimit_nofile":
				s.WorkerRlimitNofile, err = number(raw, 1024, 1048576)
			case "worker_shutdown_timeout":
				s.WorkerShutdownTimeout, err = number(raw, 1, 300)
			case "log_dir":
				if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s.LogDir) != nil || !ValidDirectory(s.LogDir) {
					err = ErrInvalid
				}
			case "lua_shared_dicts":
				var values map[string]json.RawMessage
				if json.Unmarshal(raw, &values) != nil || values == nil {
					return Settings{}, ErrInvalid
				}
				canonical, marshalErr := json.Marshal(values)
				var compact bytes.Buffer
				if marshalErr != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(canonical, compact.Bytes()) {
					return Settings{}, ErrInvalid
				}
				for name, size := range values {
					if name != "cdn_policy" {
						return Settings{}, ErrInvalid
					}
					s.PolicyBytes, err = number(size, MiB, 256*MiB)
					if s.PolicyBytes%MiB != 0 {
						err = ErrInvalid
					}
				}
			default:
				err = ErrInvalid
			}
			if err != nil {
				return Settings{}, ErrInvalid
			}
		}
	}
	if s.WorkerRlimitNofile <= s.WorkerConnections {
		return Settings{}, ErrInvalid
	}
	return s, nil
}

func ValidDirectory(value string) bool {
	return len(value) <= 4096 && value != "/" && directory.MatchString(value) && path.Clean(value) == value
}
