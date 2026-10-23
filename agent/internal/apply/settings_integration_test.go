//go:build integration

package apply

import (
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type settingsRenderer struct {
	base   render.Renderer
	origin string
}

func (r settingsRenderer) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (render.Plan, error) {
	p, e := r.base.Render(dir, b, m)
	if e != nil {
		return p, e
	}
	if r.origin != "" {
		e = state.AtomicWrite(filepath.Join(dir, "conf/sites/settings.conf"), []byte("server { listen 127.0.0.1:18090; server_name fixture.test.invalid; location / { proxy_pass "+r.origin+"; } }"))
	}
	return p, e
}

// M3-09 / U-047: pinned OpenResty syntax, effective HTTP defaults, custom pages and rollback.
func TestM309RealSettings(t *testing.T) {
	if launchLinux(t, "TestM309RealSettings") {
		return
	}
	e, s, _ := newEngineAt(t, "/fixture/final")
	base := render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Renderer = base
	e.Probe = probe.Check
	if _, err := os.Stat("/fixture/SUCCESS"); err == nil {
		must(t, e.Recover(t.Context()))
		_, p, err := e.load(e.Current())
		must(t, err)
		must(t, probe.Check(t.Context(), p))
		must(t, run.Stop(t.Context()))
		t.Log("M3-09 original identity and final custom configuration reused")
		return
	}
	must(t, e.Recover(t.Context()))
	custom := strings.Repeat("TEST ONLY custom page ", 300) + "{{request_id}}"
	s.pages = map[string]string{"domain_not_configured": custom}
	raw := `{"gzip_min_length":0,"gzip_vary":true,"origin_bind_ingress_ip":true,"proxy_request_buffering":false,"proxy_buffering":false,"proxy_cache_max_size":1048576,"proxy_cache_methods":["GET","HEAD","POST"],"proxy_max_temp_file_size":0,"proxy_next_upstream":["off"],"proxy_connect_timeout":75,"proxy_read_timeout":3,"proxy_send_timeout":3,"server_header":"TEST-ONLY-M309","client_max_body_size":1024,"keepalive_timeout":0,"large_client_header_buffers":{"count":2,"size_bytes":4096},"stream":{"proxy_connect_timeout":75,"proxy_timeout":1}}`
	must(t, json.Unmarshal([]byte(raw), &s.nginx))
	must(t, e.Apply(t.Context(), 1))
	_, p, err := e.load(1)
	must(t, err)
	must(t, probe.Check(t.Context(), p))
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Remote", strings.Split(r.RemoteAddr, ":")[0])
		w.Write([]byte("TEST ONLY origin"))
	}))
	defer origin.Close()
	e.Renderer = settingsRenderer{base: base, origin: origin.URL}
	must(t, e.Apply(t.Context(), 2))
	client := &http.Client{}
	resp, err := client.Get("http://127.0.0.1:18090/")
	must(t, err)
	body, err := io.ReadAll(resp.Body)
	must(t, resp.Body.Close())
	must(t, err)
	if resp.StatusCode != 200 || string(body) != "TEST ONLY origin" || resp.Header.Get("Server") != "TEST-ONLY-M309" || resp.Header.Get("X-Test-Remote") != "127.0.0.1" {
		t.Fatal("effective proxy settings differ", resp.StatusCode, resp.Header)
	}
	resp, err = client.Post("http://127.0.0.1:18090/", "text/plain", strings.NewReader(strings.Repeat("x", 2048)))
	must(t, err)
	must(t, resp.Body.Close())
	if resp.StatusCode != 413 {
		t.Fatal("body limit not applied", resp.StatusCode)
	}
	client.CloseIdleConnections()
	e.Renderer = fixtureRenderer{base: base, syntax: true}
	if e.Apply(t.Context(), 3) == nil {
		t.Fatal("invalid runtime syntax was accepted")
	}
	if e.Current() != 2 {
		t.Fatal("failed configuration displaced last good version")
	}
	must(t, e.Flush(t.Context()))
	// Clear the page explicitly to exercise the embedded default; keep the final baseline independent of an origin.
	e.Renderer = base
	s.pages["domain_not_configured"] = ""
	s.nginx["server_header"] = json.RawMessage(`""`)
	must(t, e.Apply(t.Context(), 4))
	_, p, err = e.load(4)
	must(t, err)
	must(t, probe.Check(t.Context(), p))
	resp, err = client.Get("http://127.0.0.1:80/")
	must(t, err)
	must(t, resp.Body.Close())
	if resp.Header.Get("Server") != "" {
		t.Fatal("explicit empty Server header leaked")
	}
	must(t, run.Stop(t.Context()))
	must(t, os.WriteFile("/fixture/SUCCESS", []byte("M3-09 real OpenResty configuration, custom page and rollback passed\n"), 0600))
}
