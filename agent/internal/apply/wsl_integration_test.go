//go:build integration && node_install_integration

package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/configbundle"
)

// Test-only renderer: the signed production bundle remains valid and empty.
// M6/M7 models are not opened by a WSL/Filebeat test. / U-037、U-043。
type wslRenderer struct {
	base Renderer
	mode string
	echo string
}

func (r wslRenderer) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (render.Plan, error) {
	p, err := r.base.Render(dir, b, m)
	if err != nil {
		return p, err
	}
	if r.mode == "syntax" {
		return p, state.AtomicWrite(filepath.Join(dir, "conf/sites/TEST-ONLY-invalid.conf"), []byte("TEST_ONLY_M310_INVALID_DIRECTIVE;\n"))
	}
	if r.mode != "traffic" {
		return p, fmt.Errorf("TEST_ONLY_INVALID_FIXTURE_MODE")
	}
	site := `{"id":"9331101","user_id":"1","user_package_id":"1","hosts":["joint.test.invalid"],"http_ports":[18490],"https_ports":[],"disable_reasons":[],"log_options":{"request_headers":true,"response_headers":true}}`
	stream := `{"id":"9331102","user_id":"1","user_package_id":"1","listens":[{"port":18492,"protocol":"TCP"}],"disabled":false}`
	if _, err = configbundle.ParseSite([]byte(site)); err != nil {
		return p, err
	}
	if _, err = configbundle.ParseStream([]byte(stream)); err != nil {
		return p, err
	}
	b.Sites = []json.RawMessage{json.RawMessage(site)}
	b.Streams = []json.RawMessage{json.RawMessage(stream)}
	raw, err := json.Marshal(b)
	if err != nil {
		return p, err
	}
	if err = state.AtomicWrite(filepath.Join(dir, "policy/TEST-ONLY-routing.json"), raw); err != nil {
		return p, err
	}
	path := filepath.Join(dir, "conf/nginx.conf")
	raw, err = os.ReadFile(path)
	if err != nil {
		return p, err
	}
	text := strings.ReplaceAll(string(raw), "/policy/config.json", "/policy/TEST-ONLY-routing.json")
	include := "include '" + dir + "/conf/http-logging.conf';"
	// A controlled WAF marker exercises real JSON append/Filebeat, not a M7 rule engine.
	text = strings.Replace(text, include, include+"\nmap $cdn_blocked_by $test_only_waf { default 0; WAF 1; }\naccess_log '/var/cdn-go-m310-logs/waf.json' cdn_3 if=$test_only_waf;", 1)
	if err = state.AtomicWrite(path, []byte(text)); err != nil {
		return p, err
	}
	// No production resources exist for this local routing contract. Do not create
	// artificial billing rows or unacknowledged usage in the production spool.
	text = `server { listen 127.0.0.1:18490; server_name joint.test.invalid;
location / {
 access_by_lua_block {
  local s=require('cdn.policy').value.sites[1]
  ngx.ctx.cdn_resource=s; ngx.ctx.cdn_kind='site'; require('cdn.logger').prepare(s)
 }
 content_by_lua_block {
  ngx.header['X-M310']='TEST_ONLY_RESPONSE'; ngx.header['X-M310-Request-ID']=ngx.var.request_id
  if ngx.var.uri:find('/blocked',1,true) then ngx.ctx.cdn_blocked_by='WAF'; return require('cdn.error_page').respond('waf') end
  ngx.say('TEST_ONLY_M310_WSL_JOINT')
 }
 log_by_lua_block { }
} }
`
	if err = state.AtomicWrite(filepath.Join(dir, "conf/sites/TEST-ONLY-joint.conf"), []byte(text)); err != nil {
		return p, err
	}
	text = "server { listen 127.0.0.1:18492; preread_by_lua_block { local s=require('cdn.policy').value.streams[1]; ngx.ctx.cdn_resource=s; ngx.ctx.cdn_kind='stream'; require('cdn.logger').stream(s) } proxy_pass " + r.echo + "; log_by_lua_block { } }\n"
	return p, state.AtomicWrite(filepath.Join(dir, "conf/streams/TEST-ONLY-joint.conf"), []byte(text))
}

// R-AGENT-04/U-037/M3-10: use the installed identity, production TLS/HMAC client,
// signed download, state machine and actual systemd-managed OpenResty on WSL.
func TestM310WSLJointApply(t *testing.T) {
	if os.Getenv("CDN_M310_WSL_FIXTURE") != "1" {
		t.Skip("only the explicitly authorized WSL fixture controller runs this test")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Fatal("real Linux amd64 fixture required")
	}
	mode := os.Getenv("CDN_M310_WSL_MODE")
	version, err := strconv.ParseUint(os.Getenv("CDN_M310_WSL_VERSION"), 10, 63)
	must(t, err)
	cfg, err := config.Load("/opt/cdn-go/agent/conf/agent.yaml")
	must(t, err)
	if !cfg.ManagedServices || cfg.Root != "/opt/cdn-go/agent" || (mode != "syntax" && mode != "traffic") {
		t.Fatal("installed owned node and explicit fixture mode required")
	}
	t.Setenv(ownership.Environment, filepath.Join(cfg.Root, "install/ownership.json"))
	store, err := state.Open(cfg.Root)
	must(t, err)
	defer func() { must(t, store.Close()) }()
	identity, _, err := store.Prepare(&pb.RegisterRequest{}, true)
	must(t, err)
	if identity == nil || identity.NodeID < 9331001 || identity.NodeID > 9331002 {
		t.Fatal("this round's isolated node identity required")
	}
	credential, err := store.Credential()
	must(t, err)
	defer clear(credential)
	h, err := client.NewHTTP(cfg)
	must(t, err)
	defer h.CloseIdleConnections()
	source := &client.Client{HTTP: h, BaseURL: cfg.MasterURL, NodeID: identity.NodeID, Credential: credential, Now: time.Now}
	engine, err := New(cfg, store, identity, source)
	must(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	must(t, engine.Recover(ctx))
	before := engine.Current()
	if before == 0 || version <= before {
		t.Fatal("existing healthy configuration and a newer signed version required")
	}
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { must(t, echo.Close()) }()
	go func() {
		for {
			c, e := echo.Accept()
			if e != nil {
				return
			}
			go func(c net.Conn) {
				defer func() {
					if e := c.Close(); e != nil {
						t.Logf("TEST ONLY echo close: %v", e)
					}
				}()
				if _, e := io.Copy(c, c); e != nil {
					t.Logf("TEST ONLY echo ended: %v", e)
				}
			}(c)
		}
	}()
	engine.Renderer = wslRenderer{base: engine.Renderer, mode: mode, echo: echo.Addr().String()}
	if mode == "syntax" && engine.journal.Completed == version && engine.journal.Pending != nil && engine.journal.Pending.ErrorCode == "CONFIG_SYNTAX_FAILED" {
		// Resume only the original durable failure when its result POST was not
		// reached; do not create another bundle or repeat the fault injection.
		err = &Failure{Code: engine.journal.Pending.ErrorCode}
	} else {
		err = engine.Apply(ctx, version)
	}
	result := map[string]any{"mode": mode, "node_id": identity.NodeID, "version": version, "before": before, "current": engine.Current()}
	if mode == "syntax" {
		var failure *Failure
		if !errors.As(err, &failure) || failure.Code != "CONFIG_SYNTAX_FAILED" || engine.Current() != before {
			t.Fatalf("expected syntax refusal retaining normal version: %v", err)
		}
		result["failure"] = failure.Code
		must(t, engine.CheckHealth(ctx))
		must(t, engine.Flush(ctx))
	} else {
		must(t, err)
		if engine.Current() != version {
			t.Fatal("actual configuration did not advance")
		}
		requests := []map[string]any{}
		for _, suffix := range []string{"ok", "blocked"} {
			req, e := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:18490/TEST_ONLY_M310_WSL_JOINT/"+suffix+"?phase="+strconv.FormatUint(version, 10), nil)
			must(t, e)
			req.Host = "joint.test.invalid"
			req.Header.Set("X-M310", "TEST_ONLY_REQUEST")
			resp, e := (&http.Client{Timeout: 3 * time.Second}).Do(req)
			must(t, e)
			_, e = io.Copy(io.Discard, resp.Body)
			must(t, e)
			must(t, resp.Body.Close())
			want := 200
			if suffix == "blocked" {
				want = 403
			}
			if resp.StatusCode != want || resp.Header.Get("X-M310-Request-ID") == "" {
				t.Fatalf("controlled actual HTTP log request failed: %d", resp.StatusCode)
			}
			requests = append(requests, map[string]any{"path": suffix, "status": resp.StatusCode, "request_id": resp.Header.Get("X-M310-Request-ID")})
		}
		c, e := net.DialTimeout("tcp", "127.0.0.1:18492", 3*time.Second)
		must(t, e)
		must(t, c.SetDeadline(time.Now().Add(3*time.Second)))
		body := []byte("TEST_ONLY_M310_WSL_JOINT_STREAM_" + strconv.FormatUint(version, 10))
		_, e = c.Write(body)
		must(t, e)
		got := make([]byte, len(body))
		_, e = io.ReadFull(c, got)
		must(t, e)
		must(t, c.Close())
		if string(got) != string(body) {
			t.Fatal("actual stream echo mismatch")
		}
		result["requests"], result["stream_bytes"] = requests, len(body)
		time.Sleep(200 * time.Millisecond)
	}
	raw, err := json.Marshal(result)
	must(t, err)
	must(t, os.WriteFile(os.Getenv("CDN_M310_WSL_OUTPUT"), raw, 0600))
}
