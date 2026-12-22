//go:build integration

package apply

import (
	"bytes"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type luaSource struct {
	*testSource
	resize bool
}

func (s *luaSource) Config(ctx context.Context, v uint64, public ed25519.PublicKey) ([]byte, configbundle.Metadata, error) {
	wire, m, err := s.testSource.Config(ctx, v, public)
	if err != nil {
		return nil, m, err
	}
	b, err := configbundle.Decode(wire)
	if err != nil {
		return nil, m, err
	}
	b.Nginx["worker_processes"] = json.RawMessage(`2`)
	b.ErrorPages = map[string]string{"waf": "<p>TEST ONLY blocked {{request_id}}</p>", "403": ""}
	if s.resize {
		b.Nginx["lua_shared_dicts"] = json.RawMessage(`{"cdn_metering":1048576}`)
	}
	wire, err = configbundle.Encode(b)
	if err != nil {
		return nil, m, err
	}
	m.SHA256 = configbundle.SHA256(wire)
	m.Size = int64(len(wire))
	m.Signature, err = configbundle.Sign(s.key, m)
	return wire, m, err
}

type luaFixture struct {
	base             render.Renderer
	cert, key        []byte
	origin, tcp, udp string
	invalid          bool
	disableCache     bool
}

func (r luaFixture) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (render.Plan, error) {
	p, err := r.base.Render(dir, b, m)
	if err != nil {
		return p, err
	}
	// The signed production bundle remains empty. Only this in-process fixture adds a separate,
	// typed local routing policy and servers; no production API or validator is relaxed for M6.
	sites := []string{
		`{"id":"1","user_id":"1","user_package_id":"1","hosts":["a.test.invalid"],"http_ports":[80],"https_ports":[443],"disable_reasons":[],"log_options":{}}`,
		`{"id":"2","user_id":"2","user_package_id":"2","hosts":["b.test.invalid"],"http_ports":[80],"https_ports":[443],"disable_reasons":[],"log_options":{"request_headers":true,"response_headers":true,"request_body":true,"request_body_limit_kib":1}}`,
		`{"id":"3","user_id":"1","user_package_id":"1","hosts":["*.test.invalid"],"http_ports":[80],"https_ports":[],"disable_reasons":[],"log_options":{}}`,
		`{"id":"4","user_id":"1","user_package_id":"1","hosts":["locked.test.invalid"],"http_ports":[80],"https_ports":[],"disable_reasons":["ADMIN_LOCK"],"log_options":{}}`,
	}
	for _, raw := range sites {
		if _, err = configbundle.ParseSite([]byte(raw)); err != nil {
			return p, err
		}
		b.Sites = append(b.Sites, json.RawMessage(raw))
	}
	streams := []string{
		`{"id":"10","user_id":"1","user_package_id":"1","listens":[{"port":18082,"protocol":"TCP"}],"disabled":false}`,
		`{"id":"11","user_id":"1","user_package_id":"1","listens":[{"port":18083,"protocol":"UDP"}],"disabled":false}`,
		`{"id":"12","user_id":"1","user_package_id":"1","listens":[{"port":18084,"protocol":"TCP"}],"disabled":true}`,
	}
	for _, raw := range streams {
		if _, err = configbundle.ParseStream([]byte(raw)); err != nil {
			return p, err
		}
		b.Streams = append(b.Streams, json.RawMessage(raw))
	}
	if r.invalid {
		b.Sites[0] = json.RawMessage(`{"id":"01"}`)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return p, err
	}
	if err = state.AtomicWrite(filepath.Join(dir, "policy/test-only-routing.json"), raw); err != nil {
		return p, err
	}
	path := filepath.Join(dir, "conf/nginx.conf")
	raw, err = os.ReadFile(path)
	if err != nil {
		return p, err
	}
	raw = bytes.ReplaceAll(raw, []byte("/policy/config.json"), []byte("/policy/test-only-routing.json"))
	if r.disableCache {
		raw = bytes.ReplaceAll(raw, []byte("\n    proxy_cache_path "), []byte("\n    # proxy_cache_path "))
	}
	if err = state.AtomicWrite(path, raw); err != nil {
		return p, err
	}
	for name, value := range map[string][]byte{"test.pem": r.cert, "test.key": r.key} {
		if err = state.AtomicWrite(filepath.Join(dir, "conf/certs", name), value); err != nil {
			return p, err
		}
	}
	cachePath := "proxy_cache_path /tmp/cdn-go-m305-cache levels=1:2 keys_zone=m305_fixture:1m use_temp_path=off;"
	cacheUse := `proxy_cache m305_fixture; proxy_cache_key "$host$request_uri"; proxy_cache_valid 200 1m;`
	if r.disableCache {
		cachePath, cacheUse = "", ""
	}
	text := fmt.Sprintf(`%s
server {
 listen 0.0.0.0:80; listen 0.0.0.0:443 ssl; http2 on;
 server_name a.test.invalid b.test.invalid locked.test.invalid *.test.invalid;
 ssl_certificate '%s/conf/certs/test.pem'; ssl_certificate_key '%s/conf/certs/test.key';
 ssl_client_hello_by_lua_block { require('cdn.tls_hello').hello(false) }
 location / { include 'M305_HTTP_HOOK';
 content_by_lua_block {
   if ngx.var.uri == '/blocked' then ngx.ctx.cdn_blocked_by='WAF'; return require('cdn.error_page').respond('waf') end
   if ngx.var.uri == '/slow' then ngx.sleep(1.3) end
   ngx.header['X-Test-Secret']='TEST_ONLY_RESPONSE_SECRET'; ngx.say('M305 real response')
 } }
 location /origin { include 'M305_HTTP_HOOK'; proxy_pass %s; }
 location /cache { include 'M305_HTTP_HOOK';
   %s proxy_pass %s; }
}
server { listen 127.0.0.1:18081; server_name a.test.invalid;
 location / { include 'M305_HTTP_HOOK'; content_by_lua_block { ngx.say('port must reject') } } }
# Test-only control, loopback inside a container with no published ports. Not a product health API.
server { listen 127.0.0.1:18090; server_name _;
 location / { content_by_lua_block {
   local json=require('cjson.safe'); local args=ngx.req.get_uri_args()
   if args.clock then ngx.say(ngx.time()); return end
   if args.oom then
     local d=ngx.shared.cdn_metering
     local key
     for _,name in ipairs(d:get_keys(0)) do if name:match('^requests:') and d:get(name)>0 then key=name;break end end
     assert(key); local before=d:get(key)
     local ok,err=d:safe_set('test-only-oversize',string.rep('x',67108864))
     assert(not ok and err=='no memory' and d:get(key)==before)
     ngx.say('non-evicting'); return
   end
   local rows,err=require('cdn.metering').instance():snapshot(tonumber(args.minute))
   if not rows then ngx.status=409; ngx.say(err); return end
   ngx.say(assert(json.encode(rows)))
 } }
}`, cachePath, dir, dir, r.origin, cacheUse, r.origin)
	if err = state.AtomicWrite(filepath.Join(dir, "conf/sites/test-only.conf"), []byte(strings.ReplaceAll(text, "M305_HTTP_HOOK", dir+"/conf/hooks/http-access.conf"))); err != nil {
		return p, err
	}
	text = fmt.Sprintf(`server { listen 127.0.0.1:18082;
 include 'M305_STREAM_HOOK'; proxy_pass %s; }
server { listen 127.0.0.1:18083 udp; proxy_responses 1; proxy_timeout 1s;
 include 'M305_STREAM_HOOK'; proxy_pass %s; }
server { listen 127.0.0.1:18084;
 include 'M305_STREAM_HOOK'; proxy_pass %s; }
server { listen 127.0.0.1:18091;
 content_by_lua_block {
   local meter=require('cdn.metering').instance(); local minutes,rows={},{}
   for _,name in ipairs(meter.dict:get_keys(0)) do
     local minute=name:match('^bucket:(%%d+):')
     if minute and tonumber(minute)+60<=ngx.now() then minutes[minute]=true end
   end
   for minute in pairs(minutes) do
     local batch,err=meter:snapshot(tonumber(minute));assert(batch,err)
     for _,row in ipairs(batch) do rows[#rows+1]=row end
   end
   ngx.say(assert(require('cjson.safe').encode(rows)))
 }
}
`, r.tcp, r.udp, r.tcp)
	return p, state.AtomicWrite(filepath.Join(dir, "conf/streams/test-only.conf"), []byte(strings.ReplaceAll(text, "M305_STREAM_HOOK", dir+"/conf/hooks/stream-preread.conf")))
}

// U-043: actual pinned OpenResty, native shared dictionaries, two workers and real protocol traffic.
func TestM305RealLua(t *testing.T) {
	if launchLinux(t, "TestM305RealLua") {
		return
	}
	e, source, _ := newEngineAt(t, "/fixture/final")
	s := &luaSource{testSource: source}
	e.Source = s
	base := render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Probe = func(ctx context.Context, p render.Plan) error {
		err := probe.Check(ctx, p)
		if err != nil {
			t.Logf("real protocol probe: %v", err)
		}
		return err
	}
	cert, key, pool := certificate(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.Header().Set("X-Test-Secret", "TEST_ONLY_RESPONSE_SECRET")
		if r.URL.Path == "/origin500" {
			w.WriteHeader(500)
		}
		_, _ = w.Write([]byte("M305 controlled origin\n"))
	}))
	defer origin.Close()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer tcp.Close()
	go func() {
		for {
			conn, err := tcp.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				raw := make([]byte, 9)
				if _, err := io.ReadFull(conn, raw); err == nil {
					_, _ = conn.Write([]byte("pong-m305"))
				}
			}()
		}
	}()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	must(t, err)
	defer udp.Close()
	go func() {
		for {
			raw := make([]byte, 32)
			_, addr, err := udp.ReadFrom(raw)
			if err != nil {
				return
			}
			_, _ = udp.WriteTo([]byte("pong-m305"), addr)
		}
	}()
	must(t, os.MkdirAll("/tmp/cdn-go-m305-cache", 0700))
	u, err := user.Lookup("nobody")
	must(t, err)
	uid, err := strconv.Atoi(u.Uid)
	must(t, err)
	gid, err := strconv.Atoi(u.Gid)
	must(t, err)
	must(t, os.Chown("/tmp/cdn-go-m305-cache", uid, gid))
	fixture := luaFixture{base: base, cert: cert, key: key, origin: origin.URL, tcp: tcp.Addr().String(), udp: udp.LocalAddr().String()}
	e.Renderer = fixture
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		for _, name := range []string{"error.log", "access.json", "stream.json"} {
			if raw, err := os.ReadFile("/var/log/cdn-go/" + name); err == nil {
				if err = state.AtomicWrite("/fixture/failed-"+name, raw); err != nil {
					t.Error(err)
				}
			}
		}
	})
	must(t, e.Recover(t.Context()))
	must(t, e.Apply(t.Context(), 1))
	defer func() { must(t, run.Stop(context.Background())) }()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 4 * time.Second}
	defer client.CloseIdleConnections()
	request := func(host, path string, body io.Reader, headers bool) (int, []byte) {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(t.Context(), method, "http://127.0.0.1:80"+path, body)
		must(t, err)
		req.Host = host
		if headers {
			req.Header.Set("Authorization", "Bearer TEST_ONLY_AUTH_SECRET")
			req.Header.Set("Cookie", "TEST_ONLY_COOKIE_SECRET")
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := client.Do(req)
		must(t, err)
		raw, err := io.ReadAll(response.Body)
		must(t, response.Body.Close())
		must(t, err)
		return response.StatusCode, raw
	}
	start := time.Now().UTC().Truncate(time.Minute)
	for _, item := range []struct {
		host, path string
		code       int
	}{{"a.test.invalid", "/ok", 200}, {"a.test.invalid", "/origin500", 500}, {"a.test.invalid", "/blocked", 403}, {"locked.test.invalid", "/ok", 403}, {"unknown.invalid", "/ok", 404}, {"a.b.test.invalid", "/ok", 404}, {"wild.test.invalid", "/ok", 200}} {
		code, body := request(item.host, item.path, nil, false)
		if code != item.code {
			t.Fatalf("route %s%s got %d", item.host, item.path, code)
		}
		if item.path == "/blocked" && (!bytes.Contains(body, []byte("TEST ONLY blocked")) || bytes.Contains(body, []byte("{{request_id}}"))) {
			t.Fatal("custom error page substitution failed")
		}
		if item.host == "locked.test.invalid" && !bytes.Contains(body, []byte("站点锁定")) {
			t.Fatal("embedded error page missing")
		}

	}
	rawBody := `{"password":"TEST_ONLY_BODY_SECRET","nested":{"api_key":"TEST_ONLY_NESTED_SECRET"},"text":"` + strings.Repeat("x", 1500) + `"}`
	code, _ := request("b.test.invalid", "/headers?token=TEST_ONLY_QUERY_SECRET&ok=yes", strings.NewReader(rawBody), true)
	if code != 200 {
		t.Fatal(code)
	}
	_, _ = request("a.test.invalid", "/headers", strings.NewReader(rawBody), true)
	for range 3 {
		_, _ = request("a.test.invalid", "/cache", nil, false)
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1:18081/", nil)
	must(t, err)
	req.Host = "a.test.invalid"
	response, err := client.Do(req)
	must(t, err)
	must(t, response.Body.Close())
	if response.StatusCode != 404 {
		t.Fatal("port boundary bypass")
	}
	// TLS Host/SNI and actual HTTP/2 multiplexed requests use the same routing/metering contract.
	secure := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "a.test.invalid", MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true}, Timeout: 4 * time.Second}
	defer secure.CloseIdleConnections()
	for _, host := range []string{"a.test.invalid", "b.test.invalid"} {
		req, err = http.NewRequestWithContext(t.Context(), "GET", "https://127.0.0.1:443/ok", nil)
		must(t, err)
		req.Host = host
		response, err = secure.Do(req)
		must(t, err)
		must(t, response.Body.Close())
		if (host == "a.test.invalid" && response.StatusCode != 200) || (host != "a.test.invalid" && response.StatusCode != 404) {
			t.Fatal("TLS host isolation failed")
		}
		if response.ProtoMajor != 2 {
			t.Fatal("fixture did not negotiate real HTTP/2")
		}
	}
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			req, err := http.NewRequestWithContext(t.Context(), "GET", "https://127.0.0.1:443/slow", nil)
			if err != nil {
				t.Error(err)
				return
			}
			req.Host = "a.test.invalid"
			res, err := secure.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			_, err = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if err != nil || res.StatusCode != 200 {
				t.Error("slow h2 request", err)
			}
		})
	}
	group.Wait()
	for range 12 {
		group.Go(func() {
			for range 30 {
				code, _ := request("a.test.invalid", "/parallel", nil, false)
				if code != 200 {
					t.Error(code)
				}
			}
		})
	}
	group.Wait()
	for range 8 {
		must(t, probe.Exchange(t.Context(), "tcp", "127.0.0.1:18082", []byte("ping-m305"), []byte("pong-m305")))
		must(t, probe.Exchange(t.Context(), "udp", "127.0.0.1:18083", []byte("ping-m305"), []byte("pong-m305")))
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:18084", time.Second)
	must(t, err)
	must(t, conn.SetDeadline(time.Now().Add(time.Second)))
	_, _ = conn.Write([]byte("blocked"))
	reply := make([]byte, 1)
	if n, _ := conn.Read(reply); n != 0 {
		t.Fatal("disabled stream forwarded bytes")
	}
	must(t, conn.Close())
	control := func(query string) (int, []byte) {
		t.Helper()
		res, err := client.Get("http://127.0.0.1:18090/?" + query)
		must(t, err)
		raw, err := io.ReadAll(res.Body)
		must(t, res.Body.Close())
		must(t, err)
		return res.StatusCode, raw
	}
	if status, raw := control("oom=1"); status != 200 || strings.TrimSpace(string(raw)) != "non-evicting" {
		t.Fatal("native non-eviction proof failed", status)
	}
	must(t, e.Apply(t.Context(), 2))
	_, _ = request("a.test.invalid", "/after-reload", nil, false)
	bad := fixture
	bad.invalid = true
	e.Renderer = bad
	if e.Apply(t.Context(), 3) == nil {
		t.Fatal("invalid Lua policy replaced healthy policy")
	}
	must(t, e.Flush(t.Context()))
	e.Renderer = fixture
	s.resize = true
	if e.Apply(t.Context(), 4) == nil {
		t.Fatal("incompatible live dictionary resize accepted")
	}
	must(t, e.Flush(t.Context()))
	s.resize = false
	_, _ = request("a.test.invalid", "/after-failed-reload", nil, false)
	end := time.Now().UTC().Truncate(time.Minute)
	// This is a real UTC boundary, not a fake clock. Wait only for the last traffic minute to finish.
	deadline := end.Add(time.Minute + 200*time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	var rows []map[string]any
	for minute := start; !minute.After(end); minute = minute.Add(time.Minute) {
		status, raw := control("minute=" + strconv.FormatInt(minute.Unix(), 10))
		if status != 200 {
			t.Fatal("ended-minute snapshot", status, string(raw))
		}
		var batch []map[string]any
		must(t, json.Unmarshal(raw, &batch))
		rows = append(rows, batch...)
	}
	streamControl, err := net.DialTimeout("tcp", "127.0.0.1:18091", time.Second)
	must(t, err)
	must(t, streamControl.SetDeadline(time.Now().Add(2*time.Second)))
	streamRows, err := io.ReadAll(io.LimitReader(streamControl, 1<<20))
	must(t, err)
	must(t, streamControl.Close())
	var batch []map[string]any
	must(t, json.Unmarshal(streamRows, &batch))
	rows = append(rows, batch...)
	// Keep one self-contained successful dataset; no retained live fixture origins or published ports.
	must(t, os.MkdirAll("/fixture/result", 0700))
	for _, name := range []string{"access.json", "stream.json", "error.log"} {
		raw, err := os.ReadFile("/var/log/cdn-go/" + name)
		must(t, err)
		must(t, state.AtomicWrite("/fixture/result/"+name, raw))
	}
	raw, err := json.MarshalIndent(rows, "", "  ")
	must(t, err)
	must(t, state.AtomicWrite("/fixture/result/metering.json", raw))
	verifyLuaAccounting(t, rows, "/fixture/result")
	if t.Failed() {
		t.Fatal("fixture traffic failed")
	}
	// Return the retained identity to the current product's empty default-deny configuration.
	e.Renderer = base
	must(t, e.Apply(t.Context(), 5))
	_, finalPlan, err := e.load(5)
	must(t, err)
	must(t, probe.Check(t.Context(), finalPlan))
	must(t, state.AtomicWrite("/fixture/result/SUCCESS", []byte("M3-05 real OpenResty validation passed; final configuration 5\n")))
	t.Logf("real UTC completion minutes %s..%s; rows=%d, versions=1/2, invalid policy and resize rolled back, final empty v5", start.Format(time.RFC3339), end.Format(time.RFC3339), len(rows))
}

func verifyLuaAccounting(t *testing.T, rows []map[string]any, dir string) {
	t.Helper()
	expected := map[string]map[string]float64{}
	workers := map[string]bool{}
	versions := map[string]bool{}
	add := func(kind, id string, key string, n float64) {
		k := kind + ":" + id
		if expected[k] == nil {
			expected[k] = map[string]float64{}
		}
		expected[k][key] += n
	}
	for _, name := range []string{"access.json", "stream.json"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		must(t, err)
		for _, secret := range []string{"TEST_ONLY_AUTH_SECRET", "TEST_ONLY_COOKIE_SECRET", "TEST_ONLY_BODY_SECRET", "TEST_ONLY_NESTED_SECRET", "TEST_ONLY_QUERY_SECRET", "TEST_ONLY_RESPONSE_SECRET"} {
			if bytes.Contains(raw, []byte(secret)) {
				t.Fatal("sensitive fixture value leaked", name)
			}
		}
		for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
			if len(line) == 0 {
				continue
			}
			var event map[string]any
			must(t, json.Unmarshal(line, &event))
			id, _ := event["site_id"].(string)
			kind := "site"
			if name == "stream.json" {
				id, _ = event["stream_id"].(string)
				kind = "stream"
			}
			if id == "" {
				continue
			}
			workers[event["worker_pid"].(string)] = true
			versions[event["config_version"].(string)] = true
			add(kind, id, "requests", 1)
			add(kind, id, "bytes_out", event["bytes_sent"].(float64))
			if kind == "site" {
				status := int(event["status"].(float64))
				if status >= 200 && status < 600 {
					add(kind, id, fmt.Sprintf("status_%dxx", status/100), 1)
				}
				blocked := id == "4" || strings.HasPrefix(event["uri_path"].(string), "/blocked")
				if blocked {
					add(kind, id, "blocked", 1)
				} else {
					add(kind, id, "body_bytes_out", event["body_bytes_sent"].(float64))
				}
				if event["cache_status"] == "HIT" {
					add(kind, id, "cache_hits", 1)
				}
				if id == "1" {
					for _, field := range []string{"req_headers_json", "resp_headers_json", "req_body"} {
						if _, present := event[field]; present {
							t.Fatal("disabled optional field emitted", field)
						}
					}
				}
				if id == "2" && event["uri_path"] == "/headers" {
					for _, field := range []string{"req_headers_json", "resp_headers_json"} {
						var object map[string]any
						must(t, json.Unmarshal([]byte(event[field].(string)), &object))
						if len(object) == 0 {
							t.Fatal("optional headers not captured")
						}
					}
					if len(event["req_body"].(string)) > 1024 {
						t.Fatal("body truncation limit exceeded")
					}
				}
			} else {
				if id == "12" {
					add(kind, id, "blocked", 1)
				} else {
					add(kind, id, "body_bytes_out", event["bytes_sent"].(float64))
				}
			}
		}
	}
	actual := map[string]map[string]float64{}
	peak := float64(0)
	for _, row := range rows {
		k := row["resource_type"].(string) + ":" + row["resource_id"].(string)
		if actual[k] == nil {
			actual[k] = map[string]float64{}
		}
		for field, value := range row {
			if n, ok := value.(float64); ok {
				actual[k][field] += n
			}
		}
		if k == "site:1" && row["peak_connections"].(float64) > peak {
			peak = row["peak_connections"].(float64)
		}
	}
	for k, counts := range expected {
		for field, want := range counts {
			if actual[k][field] != want {
				t.Fatalf("real log/counter mismatch %s %s got=%v want=%v", k, field, actual[k][field], want)
			}
		}
	}
	if len(workers) < 2 || !versions["1"] || !versions["2"] {
		t.Fatal("two-worker/reload evidence missing", workers, versions)
	}
	if peak < 2 || actual["site:1"]["cache_hits"] < 1 || actual["site:1"]["status_5xx"] < 1 || actual["stream:10"]["requests"] != 8 || actual["stream:11"]["requests"] != 8 {
		t.Fatal("traffic/sampling coverage incomplete", peak, actual)
	}
}

// M3-05: explicitly invoked reuse check; never fabricates retained state in a clean CI checkout.
func TestM305RetainedReuse(t *testing.T) {
	if os.Getenv("CDN_M305_REUSE") != "1" {
		t.Skip("retained dataset reuse requires explicit CDN_M305_REUSE=1")
	}
	if launchLinux(t, "TestM305RetainedReuse") {
		return
	}
	if _, err := os.Stat("/fixture/result/SUCCESS"); err != nil {
		t.Fatal("no passing dataset to reuse", err)
	}
	e, s, _ := newEngineAt(t, "/fixture/final")
	s.downloadError = fmt.Errorf("TEST ONLY master offline")
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
	defer func() { must(t, run.Stop(context.Background())) }()
	if e.Current() != 5 {
		t.Fatal("retained version changed", e.Current())
	}
	identity, err := e.Store.Load()
	must(t, err)
	if identity.AppliedVersion != 5 || identity.NodeID != 1 {
		t.Fatal("retained identity changed")
	}
	_, plan, err := e.load(5)
	must(t, err)
	must(t, probe.Check(t.Context(), plan))
	t.Log("retained final v5 and original identity recovered offline; HTTP 404 + TLS rejection confirmed")
}
