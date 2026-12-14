package render

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/pkg/configbundle"
)

// M6-03 R2 / §9.9 高级设置: WebSocket and site error pages render into the site server.
func TestM603RenderAdvancedOptions(t *testing.T) {
	b := m406Bundle(t)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	if err != nil {
		t.Fatal(err)
	}
	render := func(name string, a *configbundle.AdvancedOptions) string {
		site.Advanced = a
		raw, err := json.Marshal(site)
		if err != nil {
			t.Fatal(err)
		}
		b.Sites = []json.RawMessage{raw}
		work := t.TempDir()
		r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
		dir := filepath.Join(work, name)
		if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
			t.Fatal(err)
		}
		conf, err := os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
		if err != nil {
			t.Fatal(err)
		}
		return string(conf)
	}
	conf := render("on", &configbundle.AdvancedOptions{WebSocket: true, Redirects: []configbundle.RedirectRule{},
		RequestHeaders: []configbundle.HeaderRule{}, ResponseHeaders: []configbundle.HeaderRule{},
		ErrorPages: []configbundle.ErrorPage{{Code: "50x", HTML: "<p>TEST ONLY</p>"}, {Code: "404", HTML: "<p>TEST ONLY</p>"}}})
	for _, want := range []string{`set $cdn_ws_upgrade "";`, "proxy_http_version 1.1;", "proxy_set_header Upgrade $cdn_ws_upgrade;",
		"proxy_set_header Connection $cdn_ws_connection;", "proxy_intercept_errors on;",
		"error_page 404 @cdn_site_5_status_404;", "error_page 504 @cdn_site_5_status_504;",
		"location @cdn_site_5_status_502 { content_by_lua_block { require('cdn.site_rules').page(502) } }"} {
		if !strings.Contains(conf, want) {
			t.Fatal("missing advanced directive", want, conf)
		}
	}
	if strings.Contains(conf, "<p>TEST ONLY</p>") {
		t.Fatal("page HTML must stay in the policy, never in nginx config")
	}
	// M6-03 A3: Gzip and the upload limit sit in the server block.
	conf = render("transfer", &configbundle.AdvancedOptions{Redirects: []configbundle.RedirectRule{},
		RequestHeaders: []configbundle.HeaderRule{}, ResponseHeaders: []configbundle.HeaderRule{}, ErrorPages: []configbundle.ErrorPage{},
		Gzip: &configbundle.GzipPolicy{Types: []string{"text/css", "application/json"}}, UploadLimitMB: 50})
	for _, want := range []string{"gzip on;", "gzip_types text/css application/json;", "client_max_body_size 50m;"} {
		if !strings.Contains(conf, want) {
			t.Fatal("missing transfer directive", want, conf)
		}
	}
	conf = render("off", nil)
	for _, absent := range []string{"cdn_ws_upgrade", "proxy_intercept_errors", "error_page", "proxy_http_version", "gzip", "client_max_body_size"} {
		if strings.Contains(conf, absent) {
			t.Fatal("site without advanced options rendered", absent)
		}
	}
}

// M6-03 A3 / §9.9 回源设置: load methods, timeouts, keepalive and origin TLS.
func TestM603RenderOriginTuning(t *testing.T) {
	b := m406Bundle(t)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	if err != nil {
		t.Fatal(err)
	}
	site.Origin.Address = "192.0.2.98"
	site.Origin.Servers = []configbundle.OriginServer{{Address: "192.0.2.98", Weight: 1}, {Address: "192.0.2.99", Weight: 1}}
	site.Origin.LoadMethod, site.Origin.Keepalive = "URL_HASH", true
	site.Origin.ConnectTimeout, site.Origin.ReadTimeout, site.Origin.SSLProtocols = 5, 120, []string{"TLSv1.2"}
	raw, err := json.Marshal(site)
	if err != nil {
		t.Fatal(err)
	}
	b.Sites = []json.RawMessage{raw}
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	dir := filepath.Join(work, "tuning")
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
	if err != nil {
		t.Fatal(err)
	}
	conf := string(raw)
	for _, want := range []string{"{ hash $request_uri consistent; server ", "keepalive 32; }", "proxy_http_version 1.1;",
		`proxy_set_header Connection "";`, "proxy_connect_timeout 5s;", "proxy_read_timeout 120s;", "proxy_send_timeout 120s;",
		"proxy_ssl_protocols TLSv1.2;"} {
		if !strings.Contains(conf, want) {
			t.Fatal("missing tuning directive", want, conf)
		}
	}
	for _, m := range []string{"LEAST_CONN", "RANDOM"} {
		if !strings.HasSuffix(balanceDirectives[m], ";") {
			t.Fatal("balance directive", m)
		}
	}
}
