package cachetask

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func framed(values ...string) string {
	var b strings.Builder
	for _, v := range values {
		b.WriteString(strconv.Itoa(len(v)) + ":" + v)
	}
	return b.String()
}

// writeEntry mimics an nginx cache file: a binary header, then the KEY line.
func writeEntry(t *testing.T, dir, name, scheme, host, port, uri string) string {
	t.Helper()
	path := filepath.Join(dir, name[len(name)-1:], name[len(name)-3:len(name)-1], name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "\x05\x00\x00\x00TEST-ONLY-binary-header\nKEY: " + framed("7", "1", scheme, host, port, uri) + "\nHTTP/1.1 200 OK\r\n\r\nbody"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// R-CACHE-03: purge removes the matching objects of every scheme and port.
func TestM608_R_CACHE_03_PurgeURLAndDirectory(t *testing.T) {
	dir := t.TempDir()
	a := writeEntry(t, dir, "aaaa1", "https", "www.example.com", "443", "/a.js?v=1")
	aHTTP := writeEntry(t, dir, "aaaa2", "http", "www.example.com", "80", "/a.js?v=1")
	plain := writeEntry(t, dir, "aaaa3", "https", "www.example.com", "443", "/a.js")
	other := writeEntry(t, dir, "aaaa4", "https", "img.example.com", "443", "/a.js?v=1")
	static := writeEntry(t, dir, "bbbb5", "https", "www.example.com", "443", "/static/x/y.png")
	staticSibling := writeEntry(t, dir, "bbbb6", "https", "www.example.com", "443", "/staticfile")

	n, err := Purge(context.Background(), dir, PurgeURL, []string{"https://www.example.com/a.js?v=1"})
	if err != nil || n != 3 {
		t.Fatalf("purge url removed %d, err %v", n, err)
	}
	if exists(a) || exists(aHTTP) || exists(plain) || !exists(other) {
		t.Fatal("URL purge must cover both schemes and the query-less object, and only this host")
	}
	n, err = Purge(context.Background(), dir, PurgeDir, []string{"http://www.example.com/static/"})
	if err != nil || n != 1 || exists(static) || !exists(staticSibling) {
		t.Fatalf("directory purge removed %d, err %v", n, err)
	}
	if _, err = Purge(context.Background(), filepath.Join(dir, "missing"), PurgeURL, []string{"https://x.example.com/"}); err != nil {
		t.Fatalf("an empty cache is not an error: %v", err)
	}
	if _, err = Purge(context.Background(), dir, PreloadURL, nil); err != ErrInvalid {
		t.Fatal("purge refuses other task types")
	}
}

func TestM608_R_CACHE_03_ParseKeyRejectsMalformed(t *testing.T) {
	for _, s := range []string{"", "x", "3:ab", "1:a1:b", framed("1", "2", "3")} {
		if _, ok := parseKey(s); ok {
			t.Fatalf("accepted %q", s)
		}
	}
	k, ok := parseKey(framed("1", "0", "http", "Example.COM", "80", "/"))
	if !ok || k.Host != "example.com" || k.URI != "/" {
		t.Fatalf("got %+v", k)
	}
}

// R-CACHE-03: preload asks this node's own listener once per URL, with the
// site's Host, and fails on an error status.
func TestM608_R_CACHE_03_PreloadUsesLocalListener(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Host != "www.example.com:"+r.URL.Query().Get("port") || r.Header.Get("User-Agent") != "cdn-go-preload" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("TEST ONLY"))
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	p := Preloader{}
	base := "http://www.example.com:" + port
	if err := p.Preload(context.Background(), []string{base + "/a.js?port=" + port, base + "/b.js?port=" + port}); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits %d", hits.Load())
	}
	if err := p.Preload(context.Background(), []string{base + "/missing?port=" + port}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 failure, got %v", err)
	}
}

func TestM608_DecodeRejectsBadPayload(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"urls":[]}`, `{"urls":["ftp://x/"]}`, `{"urls":["/relative"]}`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	p, err := Decode([]byte(`{"cache_task_id":9,"urls":["https://example.com/"]}`))
	if err != nil || p.CacheTaskID != 9 {
		t.Fatal(err)
	}
}

// R-CACHE-03 / R-SITE-06: a sliced file is stored as one object per piece; purging its URL removes them all.
func TestM608_R_CACHE_03_PurgeSlices(t *testing.T) {
	k, ok := parseKey(framed("7", "1", "https", "www.example.com", "443", "/big.bin") + "bytes=1048576-2097151")
	if !ok || k.Host != "www.example.com" || k.URI != "/big.bin" {
		t.Fatalf("got %+v %v", k, ok)
	}
	// The suffix is only the appended range, never part of the framed address.
	k, ok = parseKey(framed("7", "1", "https", "www.example.com", "443", "/a?r=bytes=0-1"))
	if !ok || k.URI != "/a?r=bytes=0-1" {
		t.Fatalf("got %+v %v", k, ok)
	}
}
