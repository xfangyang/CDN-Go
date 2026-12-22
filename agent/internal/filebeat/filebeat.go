// Package filebeat manages the node's least-privileged log shipper. / M3-10。
package filebeat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/nginxsetting"
)

type Manager struct {
	Root         string
	RotationFile string
	AgentBinary  string
	ConfigPath   string
	Run          func(context.Context, string, ...string) error
}

func quote(s string) string { raw, _ := json.Marshal(s); return string(raw) }

// Configuration never enables setup, ILM, index creation or TLS bypass. / §10.10。
func Configuration(key *pb.ESCredentialResponse, directories []string) ([]byte, error) {
	if key == nil || key.KeyId == "" || key.ApiKey == "" || !strings.HasPrefix(key.Url, "https://") || len(directories) == 0 {
		return nil, fmt.Errorf("FILEBEAT_CONFIGURATION_INVALID")
	}
	var b strings.Builder
	b.WriteString("filebeat.inputs:\n")
	for _, stream := range []struct{ name, file string }{{"cdn-access", "access.json"}, {"cdn-stream-access", "stream.json"}, {"cdn-waf", "waf.json"}} {
		paths := []string{}
		for _, d := range directories {
			if !nginxsetting.ValidDirectory(d) {
				return nil, fmt.Errorf("FILEBEAT_LOG_DIRECTORY_INVALID")
			}
			paths = append(paths, quote(filepath.Join(d, stream.file)), quote(filepath.Join(d, stream.file)+"-*"))
		}
		fmt.Fprintf(&b, "  - type: filestream\n    id: %s\n    paths: [%s]\n    parsers: [{ndjson: {target: \"\", overwrite_keys: true, add_error_key: true}}]\n    fields: {stream: %s}\n    prospector.scanner.fingerprint.length: 64\n    publisher_pipeline.disable_host: true\n", stream.name, strings.Join(paths, ", "), stream.name)
	}
	b.WriteString(`processors:
  - decode_json_fields:
      fields: [req_headers_json]
      target: req_headers
      add_error_key: true
      when.has_fields: [req_headers_json]
  - decode_json_fields:
      fields: [resp_headers_json]
      target: resp_headers
      add_error_key: true
      when.has_fields: [resp_headers_json]
  - drop_fields:
      fields: [req_headers_json, resp_headers_json]
      ignore_missing: true
  - script:
      lang: javascript
      source: 'function process(e) { ["l2_node_id", "site_id", "stream_id", "user_id", "user_package_id"].forEach(function(k) { if (e.Get(k) === "") { e.Delete(k); } }); [["upstream_response_time", "origin_time"], ["upstream_bytes_received", "origin_bytes"]].forEach(function(p) { var parts = String(e.Get(p[0]) || "").split(/[ ,:]+/), sum = 0, seen = false; for (var i = 0; i < parts.length; i++) { if (parts[i] !== "" && isFinite(Number(parts[i]))) { sum += Number(parts[i]); seen = true; } } if (seen) { e.Put(p[1], sum); } }); }'
  - add_fields:
      target: '@metadata'
      fields: {op_type: create}
setup.template.enabled: false
setup.ilm.enabled: false
setup.ilm.check_exists: false
setup.dashboards.enabled: false
monitoring.enabled: false
http.enabled: false
logging.level: warning
logging.to_files: false
logging.metrics.enabled: false
output.elasticsearch:
`)
	fmt.Fprintf(&b, "  hosts: [%s]\n  api_key: %s\n  index: '%%{[fields.stream]}'\n  ssl.certificate_authorities: [%s]\n  ssl.verification_mode: full\n", quote(key.Url), quote(key.KeyId+":"+key.ApiKey), quote("${path.config}/es-ca.pem"))
	return []byte(b.String()), nil
}

func (m Manager) run(ctx context.Context, name string, args ...string) error {
	if m.Run != nil {
		return m.Run(ctx, name, args...)
	}
	if e := exec.CommandContext(ctx, name, args...).Run(); e != nil {
		return fmt.Errorf("FILEBEAT_COMMAND_FAILED: %w", e)
	}
	return nil
}

// Apply preserves the registry and all previously used log paths across key/path changes.
func (m Manager) Apply(ctx context.Context, key *pb.ESCredentialResponse, logDir string) error {
	if m.Root == "" {
		return nil
	} // Native fixtures without an installed shipper remain isolated.
	conf := filepath.Join(m.Root, "conf")
	if e := state.PrivateDirectory(conf); e != nil {
		return e
	}
	pathsFile := filepath.Join(conf, "log-paths.json")
	paths := []string{}
	raw, e := readOptional(pathsFile, 65536)
	if e == nil {
		if json.Unmarshal(raw, &paths) != nil {
			return fmt.Errorf("FILEBEAT_LOG_PATHS_CORRUPT")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	paths = append(paths, logDir)
	sort.Strings(paths)
	unique := []string{}
	for _, p := range paths {
		if !nginxsetting.ValidDirectory(p) {
			return fmt.Errorf("FILEBEAT_LOG_DIRECTORY_INVALID")
		}
		if len(unique) == 0 || unique[len(unique)-1] != p {
			unique = append(unique, p)
		}
	}
	raw, e = json.Marshal(unique)
	if e != nil {
		return e
	}
	if e = state.AtomicWrite(pathsFile, raw); e != nil {
		return e
	}
	if m.RotationFile != "" {
		rotation, e := Rotation(unique, m.AgentBinary, m.ConfigPath)
		if e != nil {
			return e
		}
		if e = ownership.WriteDeployment(m.RotationFile, rotation); e != nil {
			return e
		}
	}
	content, e := Configuration(key, unique)
	if e != nil {
		return e
	}
	defer clear(content)
	path := filepath.Join(conf, "filebeat.yml")
	old, readErr := readOptional(path, 1<<20)
	defer clear(old)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	ca, caErr := readOptional(filepath.Join(conf, "es-ca.pem"), 128<<10)
	if caErr != nil && !errors.Is(caErr, os.ErrNotExist) {
		return caErr
	}
	sum := sha256.Sum256(append(append([]byte{}, content...), key.CaPem...))
	receipt := []byte(hex.EncodeToString(sum[:]))
	previous, receiptErr := readOptional(filepath.Join(conf, "running.sha256"), 128)
	if receiptErr != nil && !errors.Is(receiptErr, os.ErrNotExist) {
		return receiptErr
	}
	changed := !bytes.Equal(old, content) || !bytes.Equal(ca, key.CaPem) || !bytes.Equal(previous, receipt)
	if changed {
		if e = state.AtomicWrite(filepath.Join(conf, "es-ca.pem"), key.CaPem); e != nil {
			return e
		}
		candidate := filepath.Join(conf, "candidate.yml")
		if e = state.AtomicWrite(candidate, content); e != nil {
			return e
		}
		if e = m.run(ctx, filepath.Join(m.Root, "bin/filebeat"), "test", "config", "--path.home", m.Root, "--path.config", conf, "-c", candidate); e != nil {
			return e
		}
		if e = state.AtomicWrite(path, content); e != nil {
			return e
		}
		if e = os.Remove(candidate); e != nil {
			return e
		}
	}
	// Retry a failed service restart on the next loop, even after publishing config.
	if changed {
		if e = m.run(ctx, "systemctl", "restart", "cdn-filebeat.service"); e != nil {
			return e
		}
		if e = state.AtomicWrite(filepath.Join(conf, "running.sha256"), receipt); e != nil {
			return e
		}
		return m.recordIdentity(ctx)
	}
	if e = m.run(ctx, "systemctl", "start", "cdn-filebeat.service"); e != nil {
		return e
	}
	return m.recordIdentity(ctx)
}

func readOptional(path string, limit int64) ([]byte, error) {
	if _, e := os.Lstat(path); e != nil {
		return nil, e
	}
	return crypto.ReadPrivateFile(path, limit)
}

// Rotation deliberately retains every rotated file; no copytruncate or maxage. / U-049.
func Rotation(paths []string, binary, config string) ([]byte, error) {
	if !nginxsetting.ValidDirectory(binary) || !nginxsetting.ValidDirectory(config) {
		return nil, fmt.Errorf("LOGROTATE_PATH_INVALID")
	}
	var out strings.Builder
	for _, p := range paths {
		if !nginxsetting.ValidDirectory(p) {
			return nil, fmt.Errorf("LOGROTATE_PATH_INVALID")
		}
		for _, name := range []string{"access.json", "stream.json", "waf.json", "error.log"} {
			fmt.Fprintf(&out, "%s ", quote(filepath.Join(p, name)))
		}
	}
	fmt.Fprintf(&out, "{\n daily\n rotate -1\n missingok\n notifempty\n dateext\n dateformat -%%Y%%m%%d-%%s\n nocompress\n nocopytruncate\n create 0600 root root\n sharedscripts\n postrotate\n  %s --reopen-logs --config %s\n endscript\n}\n", binary, config)
	return []byte(out.String()), nil
}

// PrepareRotation keeps every historic log directory and binds renamed inodes.
func PrepareRotation(root string) error {
	raw, e := readOptional(filepath.Join(root, "conf/log-paths.json"), 65536)
	if e != nil {
		return e
	}
	var paths []string
	if json.Unmarshal(raw, &paths) != nil {
		return fmt.Errorf("FILEBEAT_LOG_PATHS_CORRUPT")
	}
	for _, p := range paths {
		if !nginxsetting.ValidDirectory(p) {
			return fmt.Errorf("FILEBEAT_LOG_DIRECTORY_INVALID")
		}
		for _, name := range []string{"access.json", "stream.json", "waf.json", "error.log"} {
			if e = ownership.Rotated(filepath.Join(p, name)); e != nil {
				return e
			}
		}
	}
	return nil
}

// Bind the shipper registry's own UUID to this installation before purge may
// recognize its internal state files; directory location alone is insufficient.
func (m Manager) recordIdentity(ctx context.Context) error {
	journal := os.Getenv(ownership.Environment)
	if journal == "" {
		return nil
	}
	var raw []byte
	var e error
	for deadline := time.Now().Add(2 * time.Second); ; {
		raw, e = readOptional(filepath.Join(m.Root, "data/meta.json"), 4096)
		if !errors.Is(e, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("FILEBEAT_IDENTITY_UNAVAILABLE")
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	if e != nil {
		return e
	}
	var value struct {
		UUID string `json:"uuid"`
	}
	if json.Unmarshal(raw, &value) != nil {
		return fmt.Errorf("FILEBEAT_IDENTITY_INVALID")
	}
	id, e := uuid.Parse(value.UUID)
	if e != nil || id.String() != value.UUID {
		return fmt.Errorf("FILEBEAT_IDENTITY_INVALID")
	}
	return ownership.Update(journal, func(record map[string]json.RawMessage) error {
		if old := record["filebeat_uuid"]; len(old) > 0 && string(old) != quote(value.UUID) {
			return fmt.Errorf("FILEBEAT_IDENTITY_CHANGED")
		}
		record["filebeat_uuid"] = json.RawMessage(quote(value.UUID))
		return nil
	})
}
