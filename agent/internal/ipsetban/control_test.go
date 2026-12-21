package ipsetban

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// serve answers every POST /firewall on a unix socket with body, as the node's Lua does.
func serve(t *testing.T, body string) *Control {
	t.Helper()
	dir, err := os.MkdirTemp("", "fw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err = os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(dir, "mh.sock"))
	if err != nil {
		t.Skipf("unix socket unavailable: %v", err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return &Control{Directory: dir}
}

// M7-07 真机修正: cjson turns an empty Lua table into `{}`, so an idle poll of the ban queue and of the crawler
// questions answered `{"bans":{}}`. The Agent must read that as "nothing queued", not as an invalid response.
func TestM707EmptyListsFromCjsonAreNotInvalidResponses(t *testing.T) {
	for _, body := range []string{`{"bans":{}}`, `{"bans":[]}`, `{"bans":null}`, `{}`} {
		events, err := serve(t, body).DrainBans(context.Background(), 10)
		if err != nil || len(events) != 0 {
			t.Fatalf("%s: events=%v err=%v", body, events, err)
		}
	}
	questions, err := serve(t, `{"crawlers":{}}`).DrainCrawlers(context.Background(), 10)
	if err != nil || len(questions) != 0 {
		t.Fatalf("crawlers: %v %v", questions, err)
	}
	events, err := serve(t, `{"bans":[{"network":"203.0.113.9","seconds":600,"site":"7","rule":"r1","at":1,"ip":"203.0.113.9","kernel":true}]}`).DrainBans(context.Background(), 10)
	if err != nil || len(events) != 1 || events[0].Network != "203.0.113.9" || !events[0].Kernel {
		t.Fatalf("a real ban must still be read: %v %v", events, err)
	}
	if _, err = serve(t, `{"bans":"x"}`).DrainBans(context.Background(), 10); err == nil {
		t.Fatal("a malformed list must still be refused")
	}
}
