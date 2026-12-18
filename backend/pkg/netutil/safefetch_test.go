package netutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func openFetcher() SafeFetcher {
	return SafeFetcher{Blocked: func(net.IP) bool { return false }, Timeout: 5 * time.Second}
}

// M7-09: the subscription address of a WAF library is fetched without reaching the internal network. / §3 SSRF
func TestM709SafeFetcherRefusesInternalAddresses(t *testing.T) {
	hit := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer server.Close()
	for _, target := range []string{server.URL, "http://127.0.0.1:1/x", "http://[::1]/x", "http://169.254.169.254/latest/meta-data", "http://10.0.0.5/x", "http://localhost/x"} {
		if _, err := (SafeFetcher{}).Get(context.Background(), target, 1024); err == nil {
			t.Errorf("%s must be refused", target)
		}
	}
	if hit {
		t.Fatal("a loopback server was reached")
	}
	for _, target := range []string{"file:///etc/passwd", "ftp://example.com/x", "http://user:pass@example.com/x", ""} {
		if _, err := (SafeFetcher{}).Get(context.Background(), target, 1024); err == nil {
			t.Errorf("%q must be refused", target)
		}
	}
}

func TestM709SafeFetcherReadsALimitedBodyAndChecksRedirects(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":1}`)) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(strings.Repeat("x", 100))) })
	mux.HandleFunc("/chunked", func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 20; i++ {
			_, _ = w.Write([]byte("0123456789"))
			w.(http.Flusher).Flush()
		}
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) })
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	f := openFetcher()
	ctx := context.Background()
	if body, err := f.Get(ctx, server.URL+"/ok", 1024); err != nil || string(body) != `{"version":1}` {
		t.Fatalf("ok: %q %v", body, err)
	}
	if body, err := f.Get(ctx, server.URL+"/hop", 1024); err != nil || len(body) == 0 {
		t.Fatalf("a redirect is followed: %q %v", body, err)
	}
	if _, err := f.Get(ctx, server.URL+"/big", 50); !errors.Is(err, ErrFetchTooLarge) {
		t.Errorf("a long body: %v", err)
	}
	if _, err := f.Get(ctx, server.URL+"/chunked", 150); !errors.Is(err, ErrFetchTooLarge) {
		t.Errorf("a chunked body without a length: %v", err)
	}
	if body, err := f.Get(ctx, server.URL+"/chunked", 200); err != nil || len(body) != 200 {
		t.Errorf("a body exactly at the limit is accepted: %d %v", len(body), err)
	}
	for _, path := range []string{"/missing", "/loop", "/file"} {
		if _, err := f.Get(ctx, server.URL+path, 1024); err == nil {
			t.Errorf("%s must fail", path)
		}
	}
}

// Every connection is checked, so a redirect cannot lead the fetcher somewhere it may not dial.
func TestM709SafeFetcherChecksEveryConnection(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("secret")) }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	targetPort := target.Listener.Addr().(*net.TCPAddr).Port
	f := openFetcher()
	if body, err := f.Get(context.Background(), source.URL, 1024); err != nil || string(body) != "secret" {
		t.Fatalf("with nothing blocked the redirect works: %q %v", body, err)
	}
	calls := 0
	f.Blocked = func(net.IP) bool { calls++; return calls > 1 }
	if _, err := f.Get(context.Background(), source.URL, 1024); err == nil {
		t.Fatalf("the second connection (port %d) must be refused", targetPort)
	}
}
