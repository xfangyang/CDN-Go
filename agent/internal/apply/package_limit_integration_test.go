//go:build integration

package apply

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cdn-go/agent/internal/metering"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"
	"cdn-go/pkg/usageproto"
)

type packageLimitSource struct {
	*testSource
	originIP   string
	originPort int
}

func (s packageLimitSource) Config(ctx context.Context, version uint64, public ed25519.PublicKey) ([]byte, configbundle.Metadata, error) {
	wire, meta, err := s.testSource.Config(ctx, version, public)
	if err != nil || version == 1 || version == 5 {
		return wire, meta, err
	}
	b, err := configbundle.Decode(wire)
	if err != nil {
		return nil, meta, err
	}
	b.SchemaVersion = configbundle.L2SchemaVersion
	b.Node.L2Policy = &configbundle.L2NodePolicy{
		Context:   l2policy.Context{AreaID: b.Node.AreaID, Labels: []string{}},
		TrustedL1: []configbundle.L1Peer{},
	}
	limit := uint32(version - 2) // v2 unlimited, v3 one, v4 two.
	for _, spec := range []struct {
		id, host, pkg string
		disabled      []string
	}{
		{"1", "a.test.invalid", "101", []string{}},
		{"2", "b.test.invalid", "101", []string{}},
		{"3", "other.test.invalid", "102", []string{}},
		{"4", "locked.test.invalid", "101", []string{"ADMIN_LOCK"}},
		{"5", "meter.test.invalid", "101", []string{}},
	} {
		site := configbundle.HTTPSitePolicy{
			SitePolicy: configbundle.SitePolicy{ID: spec.id, UserID: "1", UserPackageID: spec.pkg,
				Hosts: []string{spec.host}, HTTPPorts: []int{80}, HTTPSPorts: []int{},
				DisableReasons: spec.disabled, LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4}},
			Origin: configbundle.OriginPolicy{Address: s.originIP, Protocol: "HTTP", HTTPPort: s.originPort,
				HTTPSPort: s.originPort, HostMode: "REQUEST_HOST"},
			Cache:                  configbundle.CachePolicy{Rules: []configbundle.CacheRule{}},
			PackageConnectionLimit: limit,
		}
		raw, err := json.Marshal(site)
		if err != nil {
			return nil, meta, err
		}
		b.Sites = append(b.Sites, raw)
	}
	wire, err = configbundle.Encode(b)
	if err != nil {
		return nil, meta, err
	}
	meta.Schema, meta.Size, meta.SHA256 = b.SchemaVersion, int64(len(wire)), configbundle.SHA256(wire)
	meta.Signature, err = configbundle.Sign(s.key, meta)
	return wire, meta, err
}

// Bind a controlled origin to the fixture container's own non-loopback address
// so the real origin validator and template run without a renderer override.
func packageLimitOrigin(t *testing.T, handler http.Handler) *net.TCPAddr {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	must(t, err)
	for _, addr := range addresses {
		prefix, err := netip.ParsePrefix(addr.String())
		if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsGlobalUnicast() || prefix.Addr().IsLoopback() {
			continue
		}
		listener, err := net.Listen("tcp4", net.JoinHostPort(prefix.Addr().String(), "0"))
		must(t, err)
		origin := httptest.NewUnstartedServer(handler)
		must(t, origin.Listener.Close())
		origin.Listener = listener
		origin.Start()
		t.Cleanup(origin.Close)
		return listener.Addr().(*net.TCPAddr)
	}
	t.Fatal("package-limit fixture requires a non-loopback IPv4 address")
	return nil
}

// R-PKG-11 / R-PKG-08: signed bundles exercise two real workers, old and
// overlapping versions, a live rollback, the error page and the usage socket.
func TestM507RealPackageConnectionLimit(t *testing.T) {
	if launchLinux(t, "TestM507RealPackageConnectionLimit") {
		return
	}
	const success = "M507 controlled origin"
	type hold struct{ started, release, aborted chan struct{} }
	holds := make(map[string]hold)
	for _, path := range []string{"/hold-v2", "/hold-v3", "/hold-v4"} {
		holds[path] = hold{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	}
	addr := packageLimitOrigin(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if active, ok := holds[r.URL.Path]; ok {
			close(active.started)
			select {
			case <-active.release:
			case <-r.Context().Done():
				close(active.aborted)
				return
			}
		}
		switch r.URL.Path {
		case "/upstream-close":
			panic(http.ErrAbortHandler)
		case "/internal-redirect":
			w.Header().Set("X-Accel-Redirect", "/ok")
			return
		}
		_, _ = io.WriteString(w, success)
	}))
	e, source, _ := newEngineAt(t, "/fixture/final")
	source.nginx = map[string]json.RawMessage{
		"log_dir":             json.RawMessage(`"/fixture/final/log-output"`),
		"worker_processes":    json.RawMessage(`2`),
		"proxy_next_upstream": json.RawMessage(`["off"]`),
	}
	e.Source = packageLimitSource{testSource: source, originIP: addr.IP.String(), originPort: addr.Port}
	e.Renderer = render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime, e.Probe = run, probe.Check
	must(t, e.Recover(t.Context()))
	if err := e.Apply(t.Context(), 1); err != nil {
		t.Fatalf("first fixture configuration: %v (%v)", err, errors.Unwrap(err))
	}
	t.Cleanup(func() { must(t, run.Stop(context.Background())) })

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 20 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	type response struct {
		status        int
		body, version string
		err           error
	}
	request := func(ctx context.Context, host, path string) response {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+path, nil)
		if err != nil {
			return response{err: err}
		}
		req.Host = host
		res, err := client.Do(req)
		if err != nil {
			return response{err: err}
		}
		body, err := io.ReadAll(res.Body)
		return response{res.StatusCode, string(body), res.Header.Get("X-CDN-Config-Version"), errors.Join(err, res.Body.Close())}
	}
	requestAfterRelease := func(ctx context.Context, host, path string) response {
		// A client may finish reading before nginx runs the previous request's log phase.
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for {
			res := request(ctx, host, path)
			if res.status != http.StatusServiceUnavailable {
				return res
			}
			select {
			case <-deadline.C:
				return res
			case <-ctx.Done():
				return response{err: ctx.Err()}
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	check := func(res response, status int, body string) {
		t.Helper()
		if res.err != nil || res.status != status || !strings.Contains(res.body, body) {
			t.Fatalf("wanted %d with %q, got %d with %q (%v)", status, body, res.status, res.body, res.err)
		}
	}
	start := func(host, path string) (<-chan response, context.CancelFunc) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		result := make(chan response, 1)
		go func() { result <- requestAfterRelease(ctx, host, path) }()
		select {
		case <-holds[path].started:
		case res := <-result:
			t.Fatalf("%s did not reach origin: status=%d, err=%v", path, res.status, res.err)
		case <-time.After(3 * time.Second):
			t.Fatalf("%s timed out before reaching origin", path)
		}
		return result, cancel
	}
	check(request(t.Context(), "a.test.invalid", "/ok"), 404, "域名未配置")
	must(t, e.Apply(t.Context(), 2))
	old, _ := start("a.test.invalid", "/hold-v2")
	check(request(t.Context(), "b.test.invalid", "/ok"), 200, success)
	must(t, e.Apply(t.Context(), 3))
	denied := func() {
		t.Helper()
		res := request(t.Context(), "meter.test.invalid", "/over-limit")
		check(res, http.StatusServiceUnavailable, "连接数超限")
		if res.version != "3" || strings.Contains(res.body, "{{request_id}}") {
			t.Fatal("503 did not come from the active generation's connection-limit page", res.version)
		}
	}
	denied()
	check(request(t.Context(), "other.test.invalid", "/ok"), 200, success)
	check(request(t.Context(), "locked.test.invalid", "/ok"), 403, "站点锁定")
	close(holds["/hold-v2"].release)
	check(<-old, 200, success)

	current, abort := start("a.test.invalid", "/hold-v3")
	denied()
	var failed <-chan response
	e.Probe = func(ctx context.Context, plan render.Plan) error {
		err := probe.Check(ctx, plan)
		if err != nil || plan.Version != 4 {
			return err
		}
		if failed == nil {
			failed, _ = start("b.test.invalid", "/hold-v4")
		}
		return errors.New("TEST ONLY force rollback after new generation accepts traffic")
	}
	var failure *Failure
	if err := e.Apply(t.Context(), 4); !errors.As(err, &failure) || failure.Code != "CONFIG_PROBE_FAILED" || failed == nil || e.Current() != 3 {
		t.Fatalf("failed live generation did not roll back to version 3: %v", err)
	}
	must(t, e.Flush(t.Context()))
	terminal := source.posts[len(source.posts)-1]
	if terminal.Version != 4 || terminal.Status != "FAILED" || terminal.RollbackVersion != 3 {
		t.Fatal("rollback was not reported", terminal)
	}
	denied()
	abort()
	if res := <-current; !errors.Is(res.err, context.Canceled) {
		t.Fatalf("client abort did not cancel the held request: %v", res.err)
	}
	select {
	case <-holds["/hold-v3"].aborted:
	case <-time.After(3 * time.Second):
		t.Fatal("client abort did not close the origin request")
	}
	denied() // The request accepted by the failed generation still holds the shared slot.
	close(holds["/hold-v4"].release)
	check(<-failed, 200, success)
	check(requestAfterRelease(t.Context(), "a.test.invalid", "/upstream-close"), 502, "")
	check(requestAfterRelease(t.Context(), "a.test.invalid", "/internal-redirect"), 200, success)
	check(requestAfterRelease(t.Context(), "b.test.invalid", "/ok"), 200, success)

	lastMinute := time.Now().UTC().Truncate(time.Minute)
	timer := time.NewTimer(time.Until(lastMinute.Add(time.Minute + 200*time.Millisecond)))
	defer timer.Stop()
	select {
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	case <-timer.C:
	}
	meter := metering.LocalSource{Directory: filepath.Join(e.EdgeRoot, "run")}
	minutes, err := meter.Minutes(t.Context(), "site")
	must(t, err)
	var total usageproto.Row
	for _, minute := range minutes {
		rows, _, err := meter.Snapshot(t.Context(), "site", minute)
		must(t, err)
		for _, row := range rows {
			if row.ResourceID != "5" {
				continue
			}
			must(t, row.Validate(time.Now()))
			total.Requests += row.Requests
			total.Status5xx += row.Status5xx
			total.Blocked += row.Blocked
			total.BodyBytesOut += row.BodyBytesOut
			total.BytesOut += row.BytesOut
			total.OriginBytes += row.OriginBytes
		}
	}
	if total.Requests != 4 || total.Status5xx != 4 || total.Blocked != 4 || total.BodyBytesOut != 0 || total.BytesOut == 0 || total.OriginBytes != 0 {
		t.Fatalf("over-limit requests had incorrect minute accounting: %+v", total)
	}
	t.Logf("Four version-3 refusals: %d actual bytes, %d billed bytes, %d origin bytes", total.BytesOut, total.BodyBytesOut, total.OriginBytes)
	must(t, e.Apply(t.Context(), 5))
}
