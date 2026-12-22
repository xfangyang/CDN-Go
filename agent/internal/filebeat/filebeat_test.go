package filebeat

import (
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"go.yaml.in/yaml/v3"
)

// M3-10 / §10.10 / U-049: three streams, header decoding, retained rotation,
// private credentials, no setup/ILM/TLS bypass and registry-preserving restarts.
func TestM310ConfigurationAndCredentialRotation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "filebeat")
	key := &pb.ESCredentialResponse{Url: "https://es.test.invalid:9200", KeyId: "TEST_ONLY_ID", ApiKey: "TEST_ONLY_SECRET", CaPem: []byte("TEST_ONLY_CA"), Generation: 1}
	calls := []string{}
	fail := true
	m := Manager{Root: root, Run: func(_ context.Context, name string, args ...string) error {
		calls = append(calls, filepath.Base(name)+" "+strings.Join(args, " "))
		if name == "systemctl" && args[0] == "restart" && fail {
			return errors.New("test-only service failure")
		}
		return nil
	}}
	if m.Apply(t.Context(), key, "/var/log/cdn-go") == nil {
		t.Fatal("expected service failure")
	}
	fail = false
	must(t, m.Apply(t.Context(), key, "/var/log/cdn-go"))
	restarts := 0
	for _, c := range calls {
		if strings.HasPrefix(c, "systemctl restart") {
			restarts++
		}
	}
	if restarts != 2 {
		t.Fatal("restart failure not retried")
	}
	raw, e := os.ReadFile(filepath.Join(root, "conf/filebeat.yml"))
	must(t, e)
	var doc map[string]any
	must(t, yaml.Unmarshal(raw, &doc))
	if doc["setup.template.enabled"] != false {
		t.Fatal("template setup enabled")
	}
	if doc["setup.ilm.enabled"] != false {
		t.Fatal("ILM enabled")
	}
	if len(doc["filebeat.inputs"].([]any)) != 3 {
		t.Fatal("three inputs required")
	}
	contains(t, string(raw), "access.json-*")
	contains(t, string(raw), "target: req_headers")
	contains(t, string(raw), "ssl.verification_mode: full")
	absent(t, string(raw), "auto_configure")
	info, e := os.Stat(filepath.Join(root, "conf/filebeat.yml"))
	must(t, e)
	if info.Mode().Perm() != 0600 {
		t.Fatal("private file required")
	}
	key.Generation = 2
	key.ApiKey = "TEST_ONLY_NEW_SECRET"
	must(t, m.Apply(t.Context(), key, "/var/log/cdn-other"))
	raw, e = os.ReadFile(filepath.Join(root, "conf/filebeat.yml"))
	must(t, e)
	contains(t, string(raw), "/var/log/cdn-go/access.json")
	contains(t, string(raw), "/var/log/cdn-other/access.json")
	absent(t, string(raw), "TEST_ONLY_SECRET")
	must(t, m.Apply(t.Context(), key, "/var/log/cdn-other"))
	if calls[len(calls)-1] != "systemctl start cdn-filebeat.service" {
		t.Fatal("unnecessary restart")
	}
	_, e = Configuration(key, []string{"/unsafe/../path"})
	if e == nil {
		t.Fatal("unsafe path accepted")
	}
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func contains(t *testing.T, s, v string) {
	t.Helper()
	if !strings.Contains(s, v) {
		t.Fatalf("missing expected configuration field %s", v)
	}
}
func absent(t *testing.T, s, v string) {
	t.Helper()
	if strings.Contains(s, v) {
		t.Fatal("unexpected configuration field")
	}
}

// M3-10/U-049: registry ownership is bound by its UUID; a replacement registry
// cannot silently be adopted just because it is in the Filebeat data path.
func TestM310FilebeatRegistryIdentityBinding(t *testing.T) {
	root := filepath.Join(t.TempDir(), "filebeat")
	must(t, state.PrivateDirectory(filepath.Join(root, "data")))
	journal := filepath.Join(t.TempDir(), "ownership.json")
	must(t, os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_INSTALLATION","files":{},"directories":{}}`), 0600))
	t.Setenv(ownership.Environment, journal)
	path := filepath.Join(root, "data/meta.json")
	must(t, os.WriteFile(path, []byte(`{"uuid":"11111111-2222-4333-8444-555555555555"}`), 0600))
	manager := Manager{Root: root}
	must(t, manager.recordIdentity(t.Context()))
	raw, e := os.ReadFile(journal)
	must(t, e)
	var saved map[string]any
	must(t, json.Unmarshal(raw, &saved))
	if saved["filebeat_uuid"] != "11111111-2222-4333-8444-555555555555" {
		t.Fatal("Filebeat UUID not bound")
	}
	must(t, os.WriteFile(path, []byte(`{"uuid":"22222222-2222-4333-8444-555555555555"}`), 0600))
	if manager.recordIdentity(t.Context()) == nil {
		t.Fatal("foreign registry identity adopted")
	}
}

func TestM310RotationRetainsHistoryWithoutDeleting(t *testing.T) {
	raw, e := Rotation([]string{"/var/log/cdn-go", "/var/log/cdn-go-history"}, "/opt/cdn-go/agent/bin/cdn-agent", "/opt/cdn-go/agent/conf/agent.yaml")
	must(t, e)
	for _, value := range []string{"daily", "rotate -1", "nocopytruncate", "nocompress", "--reopen-logs", "/var/log/cdn-go-history/access.json"} {
		contains(t, string(raw), value)
	}
	for _, value := range []string{"maxage", "rm -", "truncate -"} {
		absent(t, string(raw), value)
	}
}

// M8: upstream times and bytes are text that may list several attempts; the shipper also sends
// them as the numbers origin_time and origin_bytes so that they can be summed.
func TestM8OriginFiguresAreShippedAsNumbers(t *testing.T) {
	raw, err := Configuration(&pb.ESCredentialResponse{Url: "https://es.test.invalid:9200", KeyId: "TEST_ONLY_ID", ApiKey: "TEST_ONLY_SECRET"}, []string{"/var/log/cdn-go"})
	must(t, err)
	var doc map[string]any
	must(t, yaml.Unmarshal(raw, &doc))
	encoded, err := json.Marshal(doc["processors"])
	must(t, err)
	for _, want := range []string{"upstream_response_time", "origin_time", "upstream_bytes_received", "origin_bytes"} {
		contains(t, string(encoded), want)
	}
}
