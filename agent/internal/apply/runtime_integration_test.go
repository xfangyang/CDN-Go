//go:build integration

package apply

import (
	"bufio"
	"bytes"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func output(t *testing.T, args ...string) string {
	t.Helper()
	ctx := t.Context()
	cancel := func() {}
	if ctx.Err() != nil {
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
	}
	defer cancel()
	raw, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s failed: %v: %s", args[0], err, raw)
	}
	return strings.TrimSpace(string(raw))
}

func launchLinux(t *testing.T, testName string) bool {
	t.Helper()
	if os.Getenv("CDN_M304_LINUX") == "1" {
		return false
	}
	repo, err := filepath.Abs("../../..")
	must(t, err)
	output(t, "python3", filepath.Join(repo, "edge/build/runtime.py"), "--cached-only")
	work := os.Getenv("CDN_M304_REVIEW_DIR")
	label := "cdn-go.m304=runtime"
	if strings.HasPrefix(testName, "TestM310") {
		work = os.Getenv("CDN_M310_REVIEW_DIR")
		label = "cdn-go.m310=runtime"
	}
	if strings.HasPrefix(testName, "TestM309") {
		work = os.Getenv("CDN_M309_REVIEW_DIR")
		label = "cdn-go.m309=runtime"
	}
	if strings.HasPrefix(testName, "TestM305") {
		work = os.Getenv("CDN_M305_REVIEW_DIR")
		label = "cdn-go.m305=runtime"
	}
	if strings.HasPrefix(testName, "TestM507") {
		work = os.Getenv("CDN_M507_REVIEW_DIR")
		label = "cdn-go.m507=runtime"
	}
	if strings.HasPrefix(testName, "TestM509") {
		work = os.Getenv("CDN_M509_REVIEW_DIR")
		label = "cdn-go.m509=runtime"
	}
	if work == "" {
		work = t.TempDir()
	} else {
		must(t, os.MkdirAll(work, 0700))
	}
	binary := filepath.Join(work, "apply.test")
	build := exec.CommandContext(t.Context(), "go", "-C", filepath.Join(repo, "agent"), "test", "-c", "-tags=integration", "-o", binary, "./internal/apply")
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	raw, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("Linux test build: %v: %s", err, raw)
	}
	var lock struct {
		RuntimeMatrix []struct{ Name, Image string } `json:"runtime_matrix"`
	}
	raw, err = os.ReadFile(filepath.Join(repo, "edge/images.lock.json"))
	must(t, err)
	must(t, json.Unmarshal(raw, &lock))
	image := ""
	for _, item := range lock.RuntimeMatrix {
		if item.Name == "ubuntu:24.04" {
			image = item.Image
		}
	}
	if image == "" {
		t.Fatal("locked Ubuntu image missing")
	}
	// The fixture runs as root and leaves 0700 root-owned state in the bind
	// mount on Linux hosts; hand it back so t.TempDir can remove it.
	t.Cleanup(func() {
		owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
		if raw, err := exec.Command("docker", "run", "--rm", "--platform", "linux/amd64", "-v", work+":/fixture", image, "chown", "-R", owner, "/fixture").CombinedOutput(); err != nil {
			t.Logf("return fixture ownership: %v: %s", err, raw)
		}
	})
	version, err := os.ReadFile(filepath.Join(repo, "edge/VERSION"))
	must(t, err)
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-"+strings.TrimSpace(string(version))+"-linux-amd64.tar.gz")
	extra := []string{}
	if strings.HasPrefix(testName, "TestM310") {
		must(t, os.MkdirAll(filepath.Join(work, "final/edge"), 0700))
		extra = []string{"--tmpfs", "/fixture/final/edge/run:rw,mode=0700"}
	}
	args := append([]string{"docker", "create", "--platform", "linux/amd64", "--label", label}, extra...)
	args = append(args, "-v", work+":/fixture", "-v", archive+":/package.tar.gz:ro", "-e", "CDN_M304_LINUX=1", "-e", "CDN_M305_REUSE="+os.Getenv("CDN_M305_REUSE"), image, "sh", "-c", "mkdir /runtime && tar -xzf /package.tar.gz -C /runtime && exec /fixture/apply.test -test.run '^"+testName+"$' -test.v")
	id := output(t, args...)
	t.Cleanup(func() { output(t, "docker", "rm", "-f", id) })
	output(t, "docker", "start", id)
	code := output(t, "docker", "wait", id)
	logs := output(t, "docker", "logs", id)
	if code != "0" {
		t.Fatalf("real runtime fixture exit %s: %s", code, logs)
	}
	t.Log(logs)
	t.Log("retained runtime material:", work)
	return true
}

// M3-04: the pinned real runtime executes the same apply implementation on Linux.
func TestM304RealOpenResty(t *testing.T) {
	if launchLinux(t, "TestM304RealOpenResty") {
		return
	}
	if runtime.GOOS != "linux" {
		t.Fatal("real runtime branch requires Linux")
	}
	e, s, _ := newEngineAt(t, "/fixture/final")
	renderer := render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Renderer = renderer
	e.Runtime = run
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
	must(t, e.Apply(t.Context(), 1))
	baseline := func() {
		t.Helper()
		_, p, err := e.load(e.Current())
		must(t, err)
		must(t, probe.Check(t.Context(), p))
	}
	baseline()
	for _, item := range []struct {
		v     uint64
		alter func([]byte, *configbundle.Metadata)
	}{
		{2, func(w []byte, _ *configbundle.Metadata) { w[len(w)-1] ^= 1 }},
		{3, func(_ []byte, m *configbundle.Metadata) { m.Signature = strings.Repeat("A", 86) }},
	} {
		s.alter = item.alter
		if e.Apply(t.Context(), item.v) == nil {
			t.Fatal("bad integrity accepted")
		}
		must(t, e.Flush(t.Context()))
		baseline()
	}
	s.alter = nil
	// A valid signature over an unsupported envelope still fails before rendering.
	validSource := e.Source
	e.Source = invalidSchemaSource{s}
	if e.Apply(t.Context(), 4) == nil {
		t.Fatal("illegal schema accepted")
	}
	must(t, e.Flush(t.Context()))
	baseline()
	e.Source = validSource
	e.Renderer = fixtureRenderer{base: renderer, syntax: true}
	if e.Apply(t.Context(), 5) == nil {
		t.Fatal("real nginx -t accepted invalid syntax")
	}
	must(t, e.Flush(t.Context()))
	baseline()
	e.Renderer = renderer
	e.Runtime = &failHUP{Runtime: run}
	if e.Apply(t.Context(), 6) == nil {
		t.Fatal("HUP failure accepted")
	}
	must(t, e.Flush(t.Context()))
	baseline()
	e.Runtime = run
	e.Renderer = fixtureRenderer{base: renderer, brokenPort: true}
	e.Probe = func(ctx context.Context, p render.Plan) error {
		if err := probe.Check(ctx, p); err != nil {
			return err
		}
		if p.Version == 7 {
			return probe.HTTP(ctx, "127.0.0.1:18081", p.Version, p.SHA256)
		}
		return nil
	}
	if e.Apply(t.Context(), 7) == nil {
		t.Fatal("partially unhealthy listeners accepted")
	}
	must(t, e.Flush(t.Context()))
	baseline()
	cert, key, pool := certificate(t)
	e.Renderer = fixtureRenderer{base: renderer, cert: cert, key: key}
	e.Probe = probe.Check
	must(t, e.Apply(t.Context(), 8))
	baseline()
	for _, pair := range []struct {
		sni, host string
		code      int
	}{{"a.test.invalid", "a.test.invalid", 200}, {"b.test.invalid", "b.test.invalid", 200}, {"a.test.invalid", "unknown.test.invalid", 404}, {"a.test.invalid", "b.test.invalid", 404}} {
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: pair.sni, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}, Timeout: time.Second}
		request, err := http.NewRequestWithContext(t.Context(), "GET", "https://127.0.0.1:443/", nil)
		must(t, err)
		request.Host = pair.host
		response, err := client.Do(request)
		must(t, err)
		raw, err := io.ReadAll(response.Body)
		response.Body.Close()
		client.CloseIdleConnections()
		must(t, err)
		if response.StatusCode != pair.code {
			t.Fatal("Host/SNI boundary differs", pair, response.StatusCode, string(raw))
		}
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:443", time.Second)
	must(t, err)
	secure := tls.Client(conn, &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12})
	must(t, secure.SetDeadline(time.Now().Add(time.Second)))
	if secure.Handshake() == nil {
		t.Fatal("missing SNI was accepted")
	}
	secure.Close()
	// A separate process commits the pointer, performs HUP, then dies before the final journal commit.
	must(t, e.Store.Close())
	crash := exec.Command(os.Args[0], "-test.run", "^TestM304CrashCut$")
	crash.Env = append(os.Environ(), "CDN_M304_CRASH=1")
	raw, err := crash.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 93 {
		t.Fatalf("crash cut did not occur: %v: %s", err, raw)
	}
	restarted, source, _ := newEngineAt(t, "/fixture/final")
	restarted.Renderer = renderer
	restarted.Runtime = run
	restarted.Probe = probe.Check
	must(t, restarted.Recover(t.Context()))
	must(t, restarted.Flush(t.Context()))
	if restarted.Current() != 8 || len(source.posts) != 1 || source.posts[0].ErrorCode != "CONFIG_INTERRUPTED" {
		t.Fatal("actual process interruption did not restore v8")
	}
	// No master is consulted for restart or continued service.
	source.downloadError = errors.New("TEST ONLY master stopped")
	_, plan, err := restarted.load(8)
	must(t, err)
	must(t, probe.Check(t.Context(), plan))
	for _, name := range []string{"runtime/conf/certs/test.pem", "runtime/conf/certs/test.key", "runtime/policy/config.json"} {
		info, err := os.Stat(filepath.Join(restarted.directory(8), name))
		must(t, err)
		if info.Mode().Perm() != 0600 {
			t.Fatal("certificate/policy mode differs")
		}
	}
	must(t, run.Stop(t.Context()))
	t.Log("M3-04: actual signed bytes, real -t/HUP/HTTP/TLS, integrity/schema/syntax/HUP/partial-port failures, Host/SNI isolation, process crash recovery and master-independent service passed")
}

type invalidSchemaSource struct{ *testSource }

func (s invalidSchemaSource) Config(ctx context.Context, v uint64, pub ed25519.PublicKey) ([]byte, configbundle.Metadata, error) {
	wire, m, err := s.testSource.Config(ctx, v, pub)
	if err != nil {
		return nil, m, err
	}
	b, err := configbundle.Decode(wire)
	if err != nil {
		return nil, m, err
	}
	b.SchemaVersion = 2
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, m, err
	}
	var out bytes.Buffer
	g := gzip.NewWriter(&out)
	if _, err = g.Write(raw); err != nil {
		return nil, m, err
	}
	if err = g.Close(); err != nil {
		return nil, m, err
	}
	wire = out.Bytes()
	m.Schema = 2
	m.Size = int64(len(wire))
	m.SHA256 = configbundle.SHA256(wire)
	m.Signature, err = configbundle.Sign(s.key, m)
	return wire, m, err
}

// OpenResty drops the handshake of an ssl server without the callback the default server declares,
// so hand-written servers carry it as the templates do. / M7-04, M8
const clientHelloHook = "ssl_client_hello_by_lua_block { require('cdn.tls_hello').hello(false) }"

type fixtureRenderer struct {
	base                 render.Renderer
	syntax, brokenPort   bool
	cert, key            []byte
	tcpOrigin, udpOrigin string
}

func (r fixtureRenderer) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (render.Plan, error) {
	p, err := r.base.Render(dir, b, m)
	if err != nil {
		return p, err
	}
	if r.syntax {
		path := filepath.Join(dir, "conf/nginx.conf")
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return p, err
		}
		_, err = f.WriteString("\nTEST_ONLY_INVALID_DIRECTIVE;\n")
		return p, errors.Join(err, f.Close())
	}
	if r.brokenPort {
		if err = state.AtomicWrite(filepath.Join(dir, "conf/sites/broken.conf"), []byte("server { listen 127.0.0.1:18081; return 503; }\n")); err != nil {
			return p, err
		}
	}
	if len(r.cert) != 0 {
		if err = state.AtomicWrite(filepath.Join(dir, "conf/certs/test.pem"), r.cert); err != nil {
			return p, err
		}
		if err = state.AtomicWrite(filepath.Join(dir, "conf/certs/test.key"), r.key); err != nil {
			return p, err
		}
		for _, host := range []string{"a.test.invalid", "b.test.invalid"} {
			text := fmt.Sprintf("server { listen 0.0.0.0:443 ssl; server_name %s; ssl_certificate '%s/conf/certs/test.pem'; ssl_certificate_key '%s/conf/certs/test.key'; "+clientHelloHook+" location / { content_by_lua_block { local router=require('cdn.router'); if not router.matches({['%s']=true}) then return router.reject() end; ngx.say('TEST ONLY fixture site') } } }", host, dir, dir, host)
			if err = state.AtomicWrite(filepath.Join(dir, "conf/sites/"+host+".conf"), []byte(text)); err != nil {
				return p, err
			}
		}
	}
	if r.tcpOrigin != "" {
		text := fmt.Sprintf("server { listen 127.0.0.1:18082; proxy_pass %s; }\nserver { listen 127.0.0.1:18083 udp; proxy_timeout 1s; proxy_responses 1; proxy_pass %s; }\n", r.tcpOrigin, r.udpOrigin)
		if err = state.AtomicWrite(filepath.Join(dir, "conf/streams/test-only.conf"), []byte(text)); err != nil {
			return p, err
		}
	}
	return p, nil
}

// M3-04: protocol adapters cross actual Nginx TCP/UDP listeners and controlled local echo origins.
func TestM304RealStreamForwarding(t *testing.T) {
	if launchLinux(t, "TestM304RealStreamForwarding") {
		return
	}
	e, _, _ := newEngineAt(t, "/fixture/final")
	base := render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Renderer = base
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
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
				io.ReadFull(conn, raw)
				conn.Write([]byte("pong-m304"))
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
			udp.WriteTo([]byte("pong-m304"), addr)
		}
	}()
	v := e.journal.Completed + 1
	e.Renderer = fixtureRenderer{base: base, tcpOrigin: tcp.Addr().String(), udpOrigin: udp.LocalAddr().String()}
	e.Probe = func(ctx context.Context, p render.Plan) error {
		if err := probe.Check(ctx, p); err != nil {
			return err
		}
		if p.Version == v {
			if err := probe.Exchange(ctx, "tcp", "127.0.0.1:18082", []byte("ping-m304"), []byte("pong-m304")); err != nil {
				return err
			}
			return probe.Exchange(ctx, "udp", "127.0.0.1:18083", []byte("ping-m304"), []byte("pong-m304"))
		}
		return nil
	}
	must(t, e.Apply(t.Context(), v))
	_, plan, err := e.load(v)
	must(t, err)
	must(t, e.Probe(t.Context(), plan))
	// Leave a reusable empty-node baseline rather than a dependency on an ephemeral echo origin.
	e.Renderer = base
	e.Probe = probe.Check
	must(t, e.Apply(t.Context(), v+1))
	must(t, run.Stop(t.Context()))
	t.Log("M3-04 real TCP/UDP forwarding and application-level probes passed; final baseline version", v+1)
}

// R-SITE-05: case-insensitive DNS names, mandatory actual Host and absolute-form authority isolation.
func TestM304RealHostNormalization(t *testing.T) {
	if launchLinux(t, "TestM304RealHostNormalization") {
		return
	}
	e, _, _ := newEngineAt(t, "/fixture/final")
	base := render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime = run
	e.Renderer = base
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
	cert, key, pool := certificate(t)
	v := e.journal.Completed + 1
	e.Renderer = fixtureRenderer{base: base, cert: cert, key: key}
	must(t, e.Apply(t.Context(), v))
	for _, item := range []struct {
		sni, request string
		code         int
	}{
		{"A.TEST.INVALID", "GET / HTTP/1.1\r\nHost: A.TEST.INVALID:443\r\nConnection: close\r\n\r\n", 200},
		{"a.test.invalid", "GET / HTTP/1.0\r\n\r\n", 404},
		{"a.test.invalid", "GET https://b.test.invalid/ HTTP/1.1\r\nHost: a.test.invalid\r\nConnection: close\r\n\r\n", 404},
	} {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", "127.0.0.1:443", &tls.Config{RootCAs: pool, ServerName: item.sni, MinVersion: tls.VersionTLS12})
		must(t, err)
		must(t, conn.SetDeadline(time.Now().Add(time.Second)))
		_, err = io.WriteString(conn, item.request)
		must(t, err)
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		must(t, err)
		response.Body.Close()
		conn.Close()
		if response.StatusCode != item.code {
			t.Fatal("Host normalization boundary differs", item.sni, response.StatusCode)
		}
	}
	e.Renderer = base
	must(t, e.Apply(t.Context(), v+1))
	must(t, run.Stop(t.Context()))
	t.Log("M3-04 Host case, missing Host and authority mismatch passed; final baseline version", v+1)
}

type failHUP struct {
	Runtime
	failed bool
}

func (r *failHUP) Reload(ctx context.Context) error {
	if !r.failed {
		r.failed = true
		return errors.New("TEST ONLY HUP failure")
	}
	return r.Runtime.Reload(ctx)
}
func certificate(t *testing.T) ([]byte, []byte, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M304"}, DNSNames: []string{"a.test.invalid", "b.test.invalid"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	must(t, err)
	pk, err := x509.MarshalECPrivateKey(key)
	must(t, err)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(cert)
	return cert, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: pk}), pool
}
func TestM304CrashCut(t *testing.T) {
	if os.Getenv("CDN_M304_CRASH") != "1" {
		return
	}
	e, s, _ := newEngineAt(t, "/fixture/final")
	e.Runtime = OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Renderer = render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	e.Probe = probe.Check
	must(t, e.Recover(t.Context()))
	stage(t, e, s, 9)
	j := e.journal
	j.Flight = 9
	j.Phase = "STAGED"
	must(t, e.save(j))
	must(t, e.activate(9))
	j.Phase = "SWITCHED"
	must(t, e.save(j))
	must(t, e.Runtime.Reload(t.Context()))
	_, p, err := e.load(9)
	must(t, err)
	must(t, e.verify(t.Context(), p))
	os.Exit(93)
}
