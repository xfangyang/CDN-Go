package render

import (
	"bytes"
	"cdn-go/agent/internal/cachetask"
	"cdn-go/pkg/configbundle"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// R-SITE-06 分片回源：用带分片模块的真实 OpenResty 跑节点渲染出的配置。
// CDN_SLICE_NGINX 指向 <运行包>/nginx/sbin/nginx 时才运行。
func TestSliceRealOpenResty(t *testing.T) {
	binary := os.Getenv("CDN_SLICE_NGINX")
	if binary == "" {
		t.Skip("CDN_SLICE_NGINX is not set")
	}
	host := privateIPv4(t)
	content := make([]byte, 3<<20+4321)
	for i := range content {
		content[i] = byte(i*31 + i>>11)
	}
	var mu sync.Mutex
	var ranges []string
	seen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := ranges
		ranges = nil
		slices.Sort(out)
		return out
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	origin := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Method+" "+r.Header.Get("Range"))
		mu.Unlock()
		w.Header().Set("Cache-Control", "max-age=600")
		switch {
		case r.URL.Path == "/no-ranges": // an origin that ignores Range
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			_, _ = w.Write(content)
			return
		case r.URL.Path == "/empty" && r.Header.Get("Range") != "": // as Nginx answers for an empty file
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			_, _ = io.WriteString(w, "no such range")
			return
		case r.URL.Path == "/empty":
			w.Header().Set("Content-Length", "0")
			return
		}
		w.Header().Set("ETag", `"TEST-ONLY"`)
		http.ServeContent(w, r, "large.bin", time.Unix(1700000000, 0), bytes.NewReader(content))
	})}
	go func() { _ = origin.Serve(listener) }()
	defer func() { _ = origin.Close() }()
	originPort := listener.Addr().(*net.TCPAddr).Port
	slicedChunks := []string{"GET bytes=0-1048575", "GET bytes=1048576-2097151", "GET bytes=2097152-3145727", "GET bytes=3145728-4194303"}

	for _, layers := range []int{1, 2} {
		t.Run(strconv.Itoa(layers)+" layer", func(t *testing.T) {
			port := freePort(t)
			site := func(l2 string) json.RawMessage {
				raw, err := json.Marshal(configbundle.HTTPSitePolicy{SitePolicy: configbundle.SitePolicy{ID: "5", UserID: "1", UserPackageID: "1",
					Hosts: []string{"site.test.invalid"}, HTTPPorts: []int{port}, HTTPSPorts: []int{}, DisableReasons: []string{},
					LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4}},
					Origin: configbundle.OriginPolicy{Address: host, Protocol: "HTTP", HTTPPort: originPort, HTTPSPort: 443, HostMode: "REQUEST_HOST"},
					Cache:  configbundle.CachePolicy{Rules: []configbundle.CacheRule{{Scope: "ALL", TTLSeconds: 600, Bypass: []configbundle.CacheBypass{}, Slice: true}}},
					L2ConfigID: l2})
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			l1 := m406Bundle(t)
			l1.Sites, l1.L2 = []json.RawMessage{site("")}, nil
			var l2Cache string
			if layers == 2 {
				second := m406Bundle(t)
				second.Node.ID, second.Node.Type, second.L2 = "9", "L2", nil
				second.Node.L2Policy.TrustedL1 = []configbundle.L1Peer{{ID: "7", IPs: []string{host}}}
				second.Sites = []json.RawMessage{site("")}
				l2Cache = startNode(t, binary, second, 9, host, port).cache
				l1.L2 = &configbundle.L2Snapshot{Configs: []configbundle.L2Config{{ID: "1", Mode: "GLOBAL", LoadMethod: "ROUND_ROBIN",
					Members: m406Bundle(t).L2.Configs[0].Members[1:]}},
					Nodes: []configbundle.L2Node{{ID: "9", MainIP: host, ProbePort: port, Available: true}}}
				l1.Sites = []json.RawMessage{site("1")}
			}
			node := startNode(t, binary, l1, 7, "127.0.0.1", port)
			url := "http://127.0.0.1:" + strconv.Itoa(port) + "/large.bin"
			get := func(method, rangeHeader string) (*http.Response, []byte) {
				req, err := http.NewRequest(method, url, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Host = "site.test.invalid"
				if rangeHeader != "" {
					req.Header.Set("Range", rangeHeader)
				}
				res, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
				if err != nil {
					t.Fatal(err, node.errors(t))
				}
				defer func() { _ = res.Body.Close() }()
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err, node.errors(t))
				}
				return res, body
			}
			// The second layer is used only after its health probes succeed.
			if layers == 2 {
				url = "http://127.0.0.1:" + strconv.Itoa(port) + "/warm-up"
				base := url
				for attempt, deadline := 0, time.Now().Add(60*time.Second); ; attempt++ {
					// A new address each time, so that the answer is not the first layer's cached copy.
					url = base + "?try=" + strconv.Itoa(attempt)
					res, _ := get(http.MethodGet, "bytes=0-0")
					if strings.Contains(res.Header.Get("Via"), "L2:") {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("second layer never became healthy", res.Status, res.Header, node.errors(t))
					}
					time.Sleep(time.Second)
				}
				url = "http://127.0.0.1:" + strconv.Itoa(port) + "/large.bin"
			}
			time.Sleep(200 * time.Millisecond) // the warm-up's log phase runs after its response
			seen()
			before := node.originBytes(t)

			res, body := get(http.MethodGet, "")
			if res.StatusCode != 200 || !bytes.Equal(body, content) || !strings.HasPrefix(res.Header.Get("X-Cache-Status"), "MISS") {
				t.Fatal("first download", res.Status, len(body), res.Header, node.errors(t))
			}
			if strings.Contains(res.Header.Get("Via"), "L2:") != (layers == 2) {
				t.Fatal("unexpected route", res.Header.Get("Via"))
			}
			if got := seen(); !slices.Equal(got, slicedChunks) {
				t.Fatal("origin was not asked in 1 MiB pieces", got, node.errors(t))
			}
			res, body = get(http.MethodGet, "")
			if res.StatusCode != 200 || !bytes.Equal(body, content) || !strings.HasPrefix(res.Header.Get("X-Cache-Status"), "HIT") {
				t.Fatal("second download", res.Status, len(body), res.Header)
			}
			res, body = get(http.MethodGet, "bytes=1048570-1048585")
			if res.StatusCode != 206 || !bytes.Equal(body, content[1048570:1048586]) {
				t.Fatal("range across two pieces", res.Status, len(body))
			}
			res, _ = get(http.MethodHead, "")
			if res.StatusCode != 200 || res.ContentLength != int64(len(content)) {
				t.Fatal("HEAD", res.Status, res.ContentLength)
			}
			if got := seen(); len(got) != 0 {
				t.Fatal("cached pieces went back to the origin", got)
			}

			// One access-log line per visitor request, and no line per piece.
			time.Sleep(200 * time.Millisecond)
			raw, err := os.ReadFile(filepath.Join(node.logs, "access.json"))
			if err != nil {
				t.Fatal(err)
			}
			var lines []string
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				if strings.Contains(line, `"uri":"/large.bin"`) {
					lines = append(lines, line)
				}
			}
			if len(lines) != 4 || strings.Count(strings.Join(lines, ""), `"site_id":"5"`) != 4 {
				t.Fatal("access log", len(lines), lines)
			}
			if layers == 2 && !strings.Contains(lines[0], `"l2_node_id":"9"`) {
				t.Fatal("second layer missing from the log", lines[0])
			}
			// 回源流量要把后面几个分片一起算上。
			if got := node.originBytes(t) - before; got < len(content) || got > len(content)+8192 {
				t.Fatal("origin bytes", got, "content", len(content))
			}

			// R-CACHE-03: purging the URL removes every piece, on both layers.
			for _, dir := range []string{node.cache, l2Cache} {
				if dir == "" {
					continue
				}
				n, err := cachetask.Purge(context.Background(), dir, cachetask.PurgeURL, []string{"http://site.test.invalid/large.bin"})
				if err != nil || n != 4 {
					t.Fatal("purge", dir, n, err)
				}
			}
			res, body = get(http.MethodGet, "bytes=2097152-2097161")
			if res.StatusCode != 206 || !bytes.Equal(body, content[2097152:2097162]) || !strings.HasPrefix(res.Header.Get("X-Cache-Status"), "MISS") {
				t.Fatal("range after purge", res.Status, res.Header, node.errors(t))
			}
			if got := seen(); !slices.Equal(got, slicedChunks[2:3]) {
				t.Fatal("a small range must fetch only its piece", got)
			}

			// An origin without range support still serves the whole file, from cache the second time.
			url = "http://127.0.0.1:" + strconv.Itoa(port) + "/no-ranges"
			for _, want := range []string{"MISS", "HIT"} {
				res, body = get(http.MethodGet, "")
				if res.StatusCode != 200 || !bytes.Equal(body, content) || !strings.HasPrefix(res.Header.Get("X-Cache-Status"), want) {
					t.Fatal("origin without ranges", want, res.Status, len(body), res.Header, node.errors(t))
				}
			}
			// An empty file is a 200, although its first piece cannot be asked for.
			url = "http://127.0.0.1:" + strconv.Itoa(port) + "/empty"
			res, body = get(http.MethodGet, "")
			if res.StatusCode != 200 || len(body) != 0 || res.ContentLength != 0 {
				t.Fatal("empty file", res.Status, len(body), res.ContentLength, res.Header, node.errors(t))
			}
			if res, _ = get(http.MethodGet, "bytes=0-9"); res.StatusCode != 416 {
				t.Fatal("a visitor's own range of an empty file", res.Status)
			}
			if problems := node.errors(t); strings.Contains(problems, "lua") {
				t.Fatal(problems)
			}
		})
	}
}

type testNode struct{ logs, cache, probe string }

func (n testNode) errors(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(n.logs, "error.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// originBytes reads the metering counters through a server only this test adds.
func (n testNode) originBytes(t *testing.T) int {
	t.Helper()
	res, err := http.Get(n.probe)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	total, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal("metering probe", string(raw))
	}
	return total
}

func startNode(t *testing.T, binary string, b configbundle.Bundle, id uint64, listenIP string, port int) testNode {
	t.Helper()
	work := t.TempDir()
	dir, edge := filepath.Join(work, "generation"), filepath.Join(work, "edge")
	node := testNode{logs: filepath.Join(work, "logs"), cache: filepath.Join(work, "cache")}
	for _, path := range []string{filepath.Join(edge, "run"), node.logs, node.cache, node.cache + "-data"} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[string]string{"log_dir": node.logs, "cache_dir": node.cache} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		b.Nginx[name] = raw
	}
	r := Renderer{EdgeRoot: edge, RuntimeHome: filepath.Dir(filepath.Dir(filepath.Dir(binary))), Slice: true,
		HTTPListen: net.JoinHostPort(listenIP, strconv.Itoa(freePort(t))), HTTPSListen: net.JoinHostPort(listenIP, strconv.Itoa(freePort(t)))}
	// The site listens on its own port at listenIP; the default servers use spare ports.
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: id, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	probe := freePort(t)
	node.probe = "http://127.0.0.1:" + strconv.Itoa(probe) + "/"
	main := filepath.Join(dir, "conf/nginx.conf")
	raw, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	marker := "include '" + dir + "/conf/default-http.conf';"
	extra := "server { listen 127.0.0.1:" + strconv.Itoa(probe) + "; access_log off; header_filter_by_lua_block { } log_by_lua_block { }\n" +
		"location / { content_by_lua_block { local d, total = ngx.shared.cdn_metering, 0\n" +
		"for _, key in ipairs(d:get_keys(0)) do if key:find('^origin_bytes:') then total = total + d:get(key) end end\n" +
		"ngx.say(total) } } }\n"
	if err = os.WriteFile(main, []byte(strings.Replace(string(raw), marker, extra+marker, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(binary, "-p", work, "-c", main, "-t").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	command := exec.Command(binary, "-p", work, "-c", main, "-g", "daemon off;")
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Signal(os.Interrupt)
		_ = command.Wait()
	})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		connection, err := net.DialTimeout("tcp", net.JoinHostPort(listenIP, strconv.Itoa(port)), time.Second)
		if err == nil {
			_ = connection.Close()
			return node
		}
		if time.Now().After(deadline) {
			t.Fatal("node did not start", node.errors(t))
		}
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
}

// The signed config refuses loopback origins and peers, so use this host's own LAN address.
func privateIPv4(t *testing.T) string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil && network.IP.IsPrivate() {
			return network.IP.String()
		}
	}
	t.Skip("no private IPv4 address")
	return ""
}
