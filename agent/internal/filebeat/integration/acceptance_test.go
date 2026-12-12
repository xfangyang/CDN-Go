//go:build integration && node_install_integration

package integration

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"cdn-go/agent/internal/filebeat"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
)

type control struct {
	URL, Username, Password string
	Keys                    []struct{ ID, Secret string }
}

// M3-10/U-049/U-007: actual Filebeat 9.5.4 + TLS ES, registry reuse after
// rename/restart/key rotation. The process seam is NOT evidence of systemd VM installation.
func TestM310NativeFilebeatTLSStreamsAndRotation(t *testing.T) {
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("CDN_M310_NATIVE_FIXTURE") != "1" {
		t.Fatal("run only via scripts/tests/m310_filebeat_runtime.py")
	}
	var cfg control
	raw, e := os.ReadFile("/fixture/control.json")
	must(e)
	must(json.Unmarshal(raw, &cfg))
	if len(cfg.Keys) != 2 {
		t.Fatal("two scoped keys required")
	}
	ca, e := os.ReadFile("/fixture/ca.pem")
	must(e)
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		t.Fatal("CA invalid")
	}
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}, Timeout: 5 * time.Second}
	request := func(method, path string, body any, key int) (int, []byte) {
		var raw []byte
		if body != nil {
			raw, e = json.Marshal(body)
			must(e)
		}
		req, e := http.NewRequestWithContext(t.Context(), method, cfg.URL+path, bytes.NewReader(raw))
		must(e)
		req.Header.Set("Content-Type", "application/json")
		if key < 0 {
			req.SetBasicAuth(cfg.Username, cfg.Password)
		} else {
			req.SetBasicAuth("", "")
			req.Header.Del("Authorization")
			req.Header.Set("Authorization", "ApiKey "+encodedKey(cfg.Keys[key].ID, cfg.Keys[key].Secret))
		}
		resp, e := httpClient.Do(req)
		must(e)
		defer func() { must(resp.Body.Close()) }()
		raw, e = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		must(e)
		return resp.StatusCode, raw
	}
	root := "/fixture/final/filebeat"
	logs := "/fixture/final/logs"
	must(state.PrivateDirectory(filepath.Join(root, "bin")))
	must(state.PrivateDirectory(filepath.Join(root, "module")))
	must(state.PrivateDirectory(logs))
	content, e := os.ReadFile("/fixture/source-filebeat")
	must(e)
	must(os.WriteFile(filepath.Join(root, "bin/filebeat"), content, 0700))
	clear(content)
	version, e := exec.Command(filepath.Join(root, "bin/filebeat"), "version").Output()
	must(e)
	if !bytes.Contains(version, []byte("9.5.4")) {
		t.Fatal("unexpected Filebeat version")
	}
	logFile, e := os.OpenFile("/fixture/filebeat.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	must(e)
	defer func() { must(logFile.Close()) }()
	var process *exec.Cmd
	stop := func() {
		if process != nil {
			must(process.Process.Signal(syscall.SIGTERM))
			e := process.Wait()
			if e != nil {
				var exit *exec.ExitError
				if !errors.As(e, &exit) || exit.ExitCode() != -1 {
					t.Fatal("Filebeat exit failed")
				}
			}
			process = nil
		}
	}
	defer stop()
	manager := filebeat.Manager{Root: root, RotationFile: "/fixture/final/logrotate.conf", AgentBinary: "/opt/cdn-go/agent/bin/cdn-agent", ConfigPath: "/opt/cdn-go/agent/conf/agent.yaml", Run: func(ctx context.Context, name string, args ...string) error {
		if name != "systemctl" {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdout = logFile
			cmd.Stderr = logFile
			return cmd.Run()
		}
		if args[0] == "restart" {
			stop()
		}
		if process == nil {
			process = exec.Command(filepath.Join(root, "bin/filebeat"), "-e", "--path.home", root, "--path.config", filepath.Join(root, "conf"), "--path.data", filepath.Join(root, "data"), "--path.logs", filepath.Join(root, "logs"), "-c", filepath.Join(root, "conf/filebeat.yml"))
			process.Stdout = logFile
			process.Stderr = logFile
			return process.Start()
		}
		return nil
	}}
	key := func(index int) *pb.ESCredentialResponse {
		return &pb.ESCredentialResponse{Url: cfg.URL, KeyId: cfg.Keys[index].ID, ApiKey: cfg.Keys[index].Secret, CaPem: ca, Generation: uint64(index + 1)}
	}
	now := time.Now().UTC()
	counter := 0
	write := func(path, kind string, appendMode bool) {
		counter++
		doc := map[string]any{"@timestamp": now.Add(time.Duration(counter) * time.Second).Format(time.RFC3339Nano), "node_id": uint64(9310001), "request_id": fmt.Sprintf("TEST_ONLY_M310_%s_%d", kind, counter), "client_ip": "192.0.2.31", "status": 200, "l2_node_id": ""}
		if kind == "access" {
			doc["req_headers_json"] = `{"x-m310":"TEST_ONLY_HEADER"}`
			doc["resp_headers_json"] = `{"x-result":"TEST_ONLY_RESULT"}`
		}
		if kind == "stream" {
			doc["stream_id"] = ""
			doc["protocol"] = "tcp"
		}
		if kind == "waf" {
			doc["action"] = "log"
			doc["module"] = "TEST_ONLY"
		}
		raw, e := json.Marshal(doc)
		must(e)
		raw = append(raw, '\n')
		flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if appendMode {
			flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		f, e := os.OpenFile(path, flags, 0600)
		must(e)
		_, e = f.Write(raw)
		must(e)
		must(f.Close())
	}
	write(filepath.Join(logs, "access.json"), "access", false)
	write(filepath.Join(logs, "stream.json"), "stream", false)
	write(filepath.Join(logs, "waf.json"), "waf", false)
	must(manager.Apply(t.Context(), key(0), logs))
	count := func(stream string) int {
		status, raw := request("POST", "/"+stream+"/_search", map[string]any{"size": 20, "query": map[string]any{"term": map[string]any{"node_id": 9310001}}}, -1)
		if status != 200 {
			t.Fatalf("search status %d", status)
		}
		var value struct {
			Hits struct {
				Hits []struct {
					Source map[string]any `json:"_source"`
				} `json:"hits"`
			} `json:"hits"`
		}
		must(json.Unmarshal(raw, &value))
		if stream == "cdn-access" {
			for _, hit := range value.Hits.Hits {
				if _, present := hit.Source["req_headers_json"]; present {
					t.Fatal("undecoded header leaked")
				}
				headers, ok := hit.Source["req_headers"].(map[string]any)
				if !ok || headers["x-m310"] != "TEST_ONLY_HEADER" {
					t.Fatal("flattened header missing")
				}
				if _, present := hit.Source["l2_node_id"]; present {
					t.Fatal("empty optional id was indexed")
				}
			}
		}
		return len(value.Hits.Hits)
	}
	wait := func(stream string, want int) {
		deadline := time.Now().Add(50 * time.Second)
		for time.Now().Before(deadline) {
			if got := count(stream); got == want {
				return
			} else if got > want {
				t.Fatal("registry replay duplicated a log")
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("Filebeat stream %s did not reach %d", stream, want)
	}
	for _, stream := range []string{"cdn-access", "cdn-stream-access", "cdn-waf"} {
		wait(stream, 1)
	}
	for _, path := range []string{"/cdn-access/_search", "/TEST_ONLY_M310_FORBIDDEN/_search"} {
		status, _ := request("GET", path, nil, 0)
		if status != 403 {
			t.Fatalf("node read privilege unexpectedly returned %d", status)
		}
	}
	status, _ := request("PUT", "/_index_template/test-only-m310-forbidden", map[string]any{"index_patterns": []string{"test-only-m310-forbidden*"}}, 0)
	if status != 403 {
		t.Fatal("node template privilege widened")
	}
	status, _ = request("PUT", "/test-only-m310-forbidden/_create/1", map[string]any{"@timestamp": now.Format(time.RFC3339)}, 0)
	if status != 403 {
		t.Fatal("node arbitrary index privilege widened")
	}
	old := filepath.Join(logs, "access.json-20261024-1")
	must(os.Rename(filepath.Join(logs, "access.json"), old))
	write(old, "access", true)
	write(filepath.Join(logs, "access.json"), "access", false)
	wait("cdn-access", 3)
	stop()
	must(manager.Apply(t.Context(), key(1), logs))
	wait("cdn-access", 3)
	status, _ = request("DELETE", "/_security/api_key", map[string]any{"ids": []string{cfg.Keys[0].ID}, "owner": true}, -1)
	if status != 200 {
		t.Fatal("old key revocation failed")
	}
	status, _ = request("GET", "/", nil, 0)
	if status != 401 {
		t.Fatal("revoked old key remains usable")
	}
	write(filepath.Join(logs, "access.json"), "access", true)
	wait("cdn-access", 4)
	// A different CA must fail real TLS output validation.
	wrong := httptest.NewTLSServer(http.NotFoundHandler())
	cert := wrong.Certificate()
	wrong.Close()
	badCA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	must(os.WriteFile(filepath.Join(root, "conf/es-ca.pem"), badCA, 0600))
	cmd := exec.Command(filepath.Join(root, "bin/filebeat"), "test", "output", "--path.home", root, "--path.config", filepath.Join(root, "conf"), "-c", filepath.Join(root, "conf/filebeat.yml"))
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if cmd.Run() == nil {
		t.Fatal("Filebeat accepted an untrusted CA")
	}
	must(os.WriteFile(filepath.Join(root, "conf/es-ca.pem"), ca, 0600))
	stop()
	must(os.WriteFile("/fixture/SUCCESS", []byte("real Filebeat TLS, three streams, flattened headers, append-only privileges, rotated files, registry/key reuse passed\n"), 0600))
}

func encodedKey(id, key string) string {
	return base64.StdEncoding.EncodeToString([]byte(id + ":" + key))
}
