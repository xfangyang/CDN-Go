// Command l2-fixture runs only the isolated M4-06 acceptance environment. It is
// not installed or exposed by the product. All certificates are generated locally.
package main

import (
	"bytes"
	"cdn-go/agent/internal/apply"
	"cdn-go/agent/internal/metering"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type input struct {
	Role, MainIP, OriginIP string
	ID                     uint64
	L1                     []configbundle.L1Peer
	L2                     []configbundle.L2Node
}
type persisted struct {
	Scenario string
	Attempt  uint64
}
type source struct {
	in       input
	dir      string
	key      ed25519.PrivateKey
	scenario string
}

var fixtureRoot = "/fixture"

func read(path string) []byte {
	if fixtureRoot != "/fixture" && strings.HasPrefix(path, "/fixture/") {
		path = filepath.Join(fixtureRoot, strings.TrimPrefix(path, "/fixture/"))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return raw
}
func save(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return state.AtomicWrite(path, raw)
}
func material(name string) string { return string(read("/fixture/material/" + name)) }
func raw(value any) json.RawMessage {
	out, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return out
}

func (s *source) bundle() configbundle.Bundle {
	kind := "L1"
	if strings.HasPrefix(s.in.Role, "l2") {
		kind = "L2"
	}
	b := configbundle.Empty(configbundle.Node{ID: strconv.FormatUint(s.in.ID, 10), AreaID: "1", Type: kind,
		Name: "TEST ONLY M406 " + s.in.Role, IPs: []string{s.in.MainIP}},
		configbundle.Keys{Day: "2026-11-03", Current: base64.RawURLEncoding.EncodeToString(read("/fixture/material/challenge"))})
	b.Nginx["worker_processes"] = raw(2)
	b.Nginx["log_dir"] = raw("/var/log/cdn-go/" + s.in.Role)
	b.Nginx["cache_dir"] = raw("/var/cache/cdn-go/m406-" + s.in.Role + "-cache")
	b.Nginx["origin_bind_ingress_ip"] = raw(true)
	b.Nginx["proxy_connect_timeout"] = raw(1)
	b.Nginx["proxy_next_upstream"] = raw([]string{"off"})
	if s.scenario == "empty" {
		return b
	}
	b.SchemaVersion = configbundle.L2SchemaVersion
	b.Node.L2Policy = &configbundle.L2NodePolicy{Context: l2policy.Context{AreaID: "1", IsOverseas: true, Labels: []string{"fixture"}},
		TrustedL1: []configbundle.L1Peer{}, TrustedCAPEM: material("ca.pem")}
	if kind == "L2" {
		b.Node.L2Policy.TrustedL1 = s.in.L1
	}
	certName := "site"
	if s.scenario == "bad_cert" {
		certName = "untrusted-site"
	}
	b.Certificates = []json.RawMessage{raw(configbundle.CertificatePolicy{ID: "1", CertificatePEM: material(certName + ".pem"), PrivateKeyPEM: material(certName + ".key")})}
	protocol, originPort, originTLS := "HTTP", 8080, 8443
	if s.scenario == "origin_https" {
		protocol = "HTTPS"
	}
	site := configbundle.HTTPSitePolicy{SitePolicy: configbundle.SitePolicy{ID: "5", UserID: "1", UserPackageID: "1",
		Hosts: []string{"site.test.invalid"}, HTTPPorts: []int{80, 8081}, HTTPSPorts: []int{443, 8444}, DisableReasons: []string{},
		LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4}},
		CertificateID: "1", Origin: configbundle.OriginPolicy{Address: s.in.OriginIP, Protocol: protocol, HTTPPort: originPort, HTTPSPort: originTLS,
			HostMode: "FIXED", FixedHost: "origin.test.invalid:" + strconv.Itoa(originPort)}, Cache: configbundle.CachePolicy{Rules: []configbundle.CacheRule{}}}
	if protocol == "HTTPS" {
		site.Origin.FixedHost = "origin.test.invalid:8443"
	}
	if s.scenario == "cache_only" || s.scenario == "cache_global" {
		ttl := uint32(2)
		if kind == "L2" {
			ttl = 60
		}
		site.Cache.Rules = []configbundle.CacheRule{{Scope: "PATH", Value: "/cache", TTLSeconds: ttl,
			Bypass: []configbundle.CacheBypass{{Field: "ARG", Name: "skip", Pattern: "^yes$"}}},
			{Scope: "PATH", Value: "/uncache", TTLSeconds: ttl, Bypass: []configbundle.CacheBypass{}}}
	}
	if s.scenario == "cache_inputs" {
		ttl := uint32(2)
		if kind == "L2" {
			ttl = 60
		}
		for _, entry := range []struct{ path, field, name, pattern string }{
			{"/ip-cache", "IP", "", "^" + strings.ReplaceAll(s.in.OriginIP, ".", `\.`) + "$"},
			{"/var-cache", "VARIABLE", "remote_addr", "^" + strings.ReplaceAll(s.in.OriginIP, ".", `\.`) + "$"},
			{"/auth-cache", "VARIABLE", "http_authorization", "^TEST_ONLY_BYPASS$"},
			{"/head-bypass", "VARIABLE", "request_method", "^HEAD$"},
			{"/head-cache", "VARIABLE", "request_method", "^GET$"},
			{"/ipv6-cache", "IP", "", "^2001:db8::7$"},
			{"/ip-match", "IP", "", "^" + strings.ReplaceAll(s.in.L1[0].IPs[0], ".", `\.`) + "$"},
		} {
			site.Cache.Rules = append(site.Cache.Rules, configbundle.CacheRule{Scope: "PATH", Value: entry.path, TTLSeconds: ttl,
				Bypass: []configbundle.CacheBypass{{Field: entry.field, Name: entry.name, Pattern: entry.pattern}}})
		}
	}
	if kind == "L1" {
		mode, method := "GLOBAL", "ROUND_ROBIN"
		if s.scenario == "cache_only" {
			mode = "CACHE_ONLY"
		}
		if s.scenario == "hash" {
			method = "URL_HASH"
		}
		members := []l2policy.Member{{NodeID: s.in.L2[0].ID, Weight: 1}, {NodeID: s.in.L2[1].ID, Weight: 3}}
		if s.scenario == "conditional" || s.scenario == "conditional_disabled" {
			expression := l2policy.BuiltinOverseas()
			members[1].Condition = &expression
		}
		if s.scenario == "single" || s.scenario == "cache_inputs" {
			members = members[1:]
		}
		nodes := append([]configbundle.L2Node(nil), s.in.L2...)
		if s.scenario == "conditional_disabled" {
			nodes[1].Available = false
		}
		b.L2 = &configbundle.L2Snapshot{Configs: []configbundle.L2Config{{ID: "1", Mode: mode, LoadMethod: method, Members: members}}, Nodes: nodes}
		site.L2ConfigID = "1"
	} else if s.scenario == "recursive" {
		b.L2 = &configbundle.L2Snapshot{Configs: []configbundle.L2Config{}, Nodes: []configbundle.L2Node{}}
	}
	b.Sites = []json.RawMessage{raw(site)}
	if s.scenario == "stream" {
		b.Streams = []json.RawMessage{raw(configbundle.StreamPolicy{ID: "1", UserID: "1", UserPackageID: "1",
			Listens: []configbundle.StreamListen{{Port: 19999, Protocol: "TCP"}}})}
	}
	return b
}
func (s *source) Config(_ context.Context, version uint64, _ ed25519.PublicKey) ([]byte, configbundle.Metadata, error) {
	b := s.bundle()
	wire, err := configbundle.Encode(b)
	if err != nil {
		return nil, configbundle.Metadata{}, err
	}
	m := configbundle.Metadata{NodeID: s.in.ID, Version: version, Schema: b.SchemaVersion, SHA256: configbundle.SHA256(wire), Size: int64(len(wire))}
	m.Signature, err = configbundle.Sign(s.key, m)
	return wire, m, err
}
func (s *source) ConfigResult(_ context.Context, value *pb.ConfigResultRequest) error {
	return save(filepath.Join(s.dir, "result-"+strconv.FormatUint(value.Version, 10)+".json"), value)
}

type fixtureRenderer struct {
	render.Renderer
	source    *source
	socketDir string
}

func (r fixtureRenderer) Render(dir string, b configbundle.Bundle, m configbundle.Metadata) (render.Plan, error) {
	p, err := r.Renderer.Render(dir, b, m)
	if err != nil {
		return p, err
	}
	// Docker Desktop bind mounts cannot chmod Unix sockets. Only the fixture
	// relocates these two listeners onto native Linux storage; production stays unchanged.
	path := filepath.Join(dir, "conf/nginx.conf")
	config := read(path)
	for _, name := range []string{"mh.sock", "ms.sock"} {
		old := []byte(filepath.Join(r.EdgeRoot, "run", name))
		if bytes.Count(config, old) != 1 {
			return p, errors.New("FIXTURE_SOCKET_TEMPLATE_MISMATCH")
		}
		config = bytes.ReplaceAll(config, old, []byte(filepath.Join(r.socketDir, name)))
	}
	if err = state.AtomicWrite(path, config); err != nil {
		return p, err
	}
	// A fixture-only loopback observer, not a product endpoint or source of business policy.
	observer := `server { listen 127.0.0.1:19091; access_log off;
header_filter_by_lua_block { return } log_by_lua_block { return }
location = /health { content_by_lua_block {
local l=require('cdn.l2'); local result={};
for id,node in pairs(l.nodes or {}) do result[id]=l.health(ngx.shared.cdn_l2,node) or {} end
ngx.say(assert(require('cjson.safe').encode(result)))
} } }`
	if err = state.AtomicWrite(filepath.Join(dir, "conf/sites/test-only-observer.conf"), []byte(observer)); err != nil {
		return p, err
	}
	if r.source.scenario == "syntax_failure" {
		path := filepath.Join(dir, "conf/nginx.conf")
		return p, state.AtomicWrite(path, append(read(path), []byte("\nTEST_ONLY_M406_INVALID_DIRECTIVE;\n")...))
	}
	return p, nil
}

type fixture struct {
	mu        sync.Mutex
	in        input
	dir       string
	store     *state.Store
	engine    *apply.Engine
	runtime   apply.OpenResty
	source    *source
	state     persisted
	probe     net.Listener
	socketDir string
}

func prepareSockets(role string) (string, error) {
	switch role {
	case "l1a", "l1b", "l2a", "l2b":
	default:
		return "", errors.New("FIXTURE_ROLE_INVALID")
	}
	dir := filepath.Join("/run/cdn-go-m406", role)
	if err := state.PrivateDirectory(dir); err != nil {
		return "", err
	}
	for _, name := range []string{"mh.sock", "ms.sock"} {
		path := filepath.Join(dir, name)
		prior, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if prior.Mode()&os.ModeSocket == 0 {
			return "", errors.New("FIXTURE_SOCKET_PATH_UNSAFE")
		}
		conn, dialErr := net.DialTimeout("unix", path, 250*time.Millisecond)
		if dialErr == nil {
			return "", errors.Join(errors.New("FIXTURE_SOCKET_IN_USE"), conn.Close())
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) && !errors.Is(dialErr, os.ErrNotExist) {
			return "", dialErr
		}
		current, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !os.SameFile(prior, current) || current.Mode()&os.ModeSocket == 0 {
			return "", errors.New("FIXTURE_SOCKET_CHANGED")
		}
		if err = os.Remove(path); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func openFixture(in input, dir string) (*fixture, error) {
	store, err := state.Open(filepath.Join(dir, "agent"))
	if err != nil {
		return nil, err
	}
	key := ed25519.PrivateKey(read("/fixture/material/signing.key"))
	identity, err := store.Load()
	if err != nil {
		return nil, err
	}
	token := ""
	if identity == nil {
		token = strings.Repeat("A", 43)
	}
	identity, _, err = store.Prepare(&pb.RegisterRequest{InstallToken: token, MainIp: in.MainIP,
		Hostname: "TEST ONLY M406 " + in.Role, Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY M406",
		OpenrestyVersion: "1.31.1.1-cdn.1", Capabilities: []string{"l2-routing-v1"}, SupportedSchemaVersions: []uint32{1, 2}}, false)
	if err != nil {
		return nil, err
	}
	if identity.NodeID == 0 {
		if err = store.Registered(identity, &pb.RegisterResponse{NodeId: in.ID, HeartbeatIntervalSeconds: 15, ConfigSigningPublicKey: key.Public().(ed25519.PublicKey)}); err != nil {
			return nil, err
		}
	}
	f := &fixture{in: in, dir: dir, store: store, state: persisted{Scenario: "rr"}}
	if f.socketDir, err = prepareSockets(in.Role); err != nil {
		return nil, err
	}
	if data, err := os.ReadFile(filepath.Join(dir, "fixture-state.json")); err == nil {
		if err = json.Unmarshal(data, &f.state); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f.source = &source{in: in, dir: dir, key: key, scenario: f.state.Scenario}
	edge := filepath.Join(dir, "edge")
	f.runtime = apply.OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: edge}
	f.engine = &apply.Engine{Store: store, Source: f.source, NodeID: in.ID, Public: key.Public().(ed25519.PublicKey), EdgeRoot: edge,
		Renderer: fixtureRenderer{Renderer: render.Renderer{EdgeRoot: edge, RuntimeHome: "/runtime/cdn-openresty"}, source: f.source, socketDir: f.socketDir}, Runtime: f.runtime, Probe: probe.Check}
	if err = f.engine.Recover(context.Background()); err != nil {
		return nil, err
	}
	if f.engine.Current() == 0 {
		if err = f.apply("rr"); err != nil {
			return nil, err
		}
	}
	if strings.HasPrefix(in.Role, "l2") {
		if err = f.setProbe(true); err != nil {
			return nil, err
		}
	}
	return f, nil
}
func (f *fixture) apply(scenario string) error {
	prior := f.source.scenario
	f.source.scenario = scenario
	f.state.Attempt++
	err := f.engine.Apply(context.Background(), f.state.Attempt)
	if err == nil {
		f.state.Scenario = scenario
	} else {
		f.source.scenario = prior
	}
	return errors.Join(err, save(filepath.Join(f.dir, "fixture-state.json"), f.state))
}
func (f *fixture) setProbe(enabled bool) error {
	if !enabled && f.probe != nil {
		err := f.probe.Close()
		f.probe = nil
		return err
	}
	if !enabled || f.probe != nil {
		return nil
	}
	listener, err := net.Listen("tcp", "0.0.0.0:18080")
	if err != nil {
		return err
	}
	f.probe = listener
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if err := conn.Close(); err != nil {
				fmt.Fprintln(os.Stderr, "FIXTURE_PROBE_CLOSE_FAILED", err)
			}
		}
	}()
	return nil
}

type requestInput struct {
	Target, Scheme, Host, Path, Method, SNI string
	Port                                    int
	Headers                                 map[string]string
	TLSReject, NoSNI                        bool
}
type responseOutput struct {
	Status  int
	Headers http.Header
	Body    string
}

type alertConn struct {
	net.Conn
	incoming []byte
}

func (c *alertConn) Read(out []byte) (int, error) {
	n, err := c.Conn.Read(out)
	if len(c.incoming)+n <= 4096 {
		c.incoming = append(c.incoming, out[:n]...)
	}
	return n, err
}

func request(ctx context.Context, in requestInput, localIP string) (output responseOutput, err error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(material("ca.pem"))) {
		return responseOutput{}, errors.New("fixture CA missing")
	}
	if in.SNI == "" {
		in.SNI, _ = l2policy.CanonicalHost(in.Host)
	}
	if in.Method == "" {
		in.Method = "GET"
	}
	if in.Port == 0 {
		in.Port = 80
		if in.Scheme == "https" {
			in.Port = 443
		}
	}
	dialer := &net.Dialer{Timeout: 2 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)}}
	if in.TLSReject {
		conn, dialErr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(in.Target, strconv.Itoa(in.Port)))
		if dialErr != nil {
			return responseOutput{}, dialErr
		}
		defer func() { err = errors.Join(err, conn.Close()) }()
		if err = conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return responseOutput{}, err
		}
		sni := "unknown.test.invalid"
		if in.NoSNI {
			sni = in.Target
		} // Literal IP suppresses SNI, with normal certificate verification.
		recorder := &alertConn{Conn: conn}
		secure := tls.Client(recorder, &tls.Config{RootCAs: pool, ServerName: sni, MinVersion: tls.VersionTLS12})
		err = secure.HandshakeContext(ctx)
		if err == nil {
			return responseOutput{}, errors.New("fixture accepted missing/unknown SNI")
		}
		for data := recorder.incoming; len(data) >= 5; {
			size := int(data[3])*256 + int(data[4])
			if size > len(data)-5 {
				break
			}
			if data[0] == 21 && size == 2 && data[5] == 2 && data[6] == 112 {
				return responseOutput{Body: "TLS_REJECTED_FATAL_UNRECOGNIZED_NAME_112"}, nil
			}
			data = data[5+size:]
		}
		return responseOutput{}, errors.Join(errors.New("fixture did not receive the required TLS alert"), err)
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: in.SNI, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, net.JoinHostPort(in.Target, strconv.Itoa(in.Port)))
		}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, in.Method, in.Scheme+"://"+in.Host+in.Path, nil)
	if err != nil {
		return responseOutput{}, err
	}
	req.Host = in.Host
	for key, value := range in.Headers {
		req.Header.Set(key, value)
	}
	res, err := client.Do(req)
	if err != nil {
		return responseOutput{}, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return responseOutput{Status: res.StatusCode, Headers: res.Header, Body: string(body)}, err
}

func respond(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(500)
		value = map[string]any{"error": err.Error(), "result": value}
	}
	if err = json.NewEncoder(w).Encode(value); err != nil {
		fmt.Fprintln(os.Stderr, "FIXTURE_RESPONSE_FAILED", err)
	}
}
func controller(in input, dir string, node *fixture) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /request", func(w http.ResponseWriter, r *http.Request) {
		var value requestInput
		err := json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&value)
		var result responseOutput
		if err == nil {
			result, err = request(r.Context(), value, in.MainIP)
		}
		respond(w, result, err)
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		value := map[string]any{"role": in.Role, "main_ip": in.MainIP}
		if node != nil {
			node.mu.Lock()
			defer node.mu.Unlock()
			identity, err := node.store.Load()
			if err != nil {
				respond(w, nil, err)
				return
			}
			value["version"], value["attempt"], value["scenario"], value["installation_id"] = node.engine.Current(), node.state.Attempt, node.state.Scenario, identity.InstallationID
			value["socket_directory"] = node.socketDir
			client := &http.Client{Timeout: time.Second}
			res, err := client.Get("http://127.0.0.1:19091/health")
			if err != nil {
				respond(w, nil, err)
				return
			}
			var health any
			err = errors.Join(json.NewDecoder(res.Body).Decode(&health), res.Body.Close())
			if err != nil {
				respond(w, nil, err)
				return
			}
			value["health"] = health
		}
		respond(w, value, nil)
	})
	if in.Role == "origin" {
		mux.HandleFunc("GET /observations", func(w http.ResponseWriter, _ *http.Request) {
			data, err := os.ReadFile(filepath.Join(dir, "observations.ndjson"))
			if err != nil {
				respond(w, nil, err)
				return
			}
			values := []json.RawMessage{}
			for _, line := range bytes.Split(bytes.TrimSpace(data), []byte{'\n'}) {
				if len(line) > 0 {
					values = append(values, json.RawMessage(line))
				}
			}
			respond(w, values, nil)
		})
	}
	if node != nil {
		mux.HandleFunc("GET /ipc", func(w http.ResponseWriter, r *http.Request) {
			info, err := os.Lstat(node.socketDir)
			if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
				respond(w, nil, errors.New("FIXTURE_SOCKET_DIRECTORY_INVALID"))
				return
			}
			result := map[string]any{"directory": node.socketDir, "directory_mode": "0700", "sockets": map[string]any{}}
			for _, pair := range []struct{ kind, name string }{{"site", "mh.sock"}, {"stream", "ms.sock"}} {
				path := filepath.Join(node.socketDir, pair.name)
				file, err := os.Lstat(path)
				if err != nil || file.Mode()&os.ModeSocket == 0 {
					respond(w, nil, errors.New("FIXTURE_SOCKET_MISSING"))
					return
				}
				stat, ok := file.Sys().(*syscall.Stat_t)
				if !ok || stat.Uid != 0 {
					respond(w, nil, errors.New("FIXTURE_SOCKET_OWNER_INVALID"))
					return
				}
				minutes, err := (&metering.LocalSource{Directory: node.socketDir}).Minutes(r.Context(), pair.kind)
				if err != nil {
					respond(w, nil, err)
					return
				}
				result["sockets"].(map[string]any)[pair.kind] = map[string]any{"path": path, "mode": fmt.Sprintf("%04o", file.Mode().Perm()), "owner_uid": stat.Uid, "minutes": minutes}
			}
			respond(w, result, nil)
		})
		mux.HandleFunc("POST /apply", func(w http.ResponseWriter, r *http.Request) {
			node.mu.Lock()
			defer node.mu.Unlock()
			var value struct{ Scenario string }
			err := json.NewDecoder(r.Body).Decode(&value)
			if err == nil {
				err = node.apply(value.Scenario)
			}
			respond(w, map[string]any{"version": node.engine.Current(), "attempt": node.state.Attempt, "scenario": node.state.Scenario}, err)
		})
		mux.HandleFunc("POST /probe", func(w http.ResponseWriter, r *http.Request) {
			node.mu.Lock()
			defer node.mu.Unlock()
			var value struct{ Enabled bool }
			err := json.NewDecoder(r.Body).Decode(&value)
			if err == nil {
				err = node.setProbe(value.Enabled)
			}
			respond(w, value, err)
		})
		mux.HandleFunc("GET /access", func(w http.ResponseWriter, _ *http.Request) {
			data, err := os.ReadFile("/var/log/cdn-go/" + in.Role + "/access.json")
			if err == nil {
				err = state.AtomicWrite(filepath.Join(dir, "access.json"), data)
			}
			if err != nil {
				respond(w, nil, err)
				return
			}
			w.Header().Set("Content-Type", "application/x-ndjson")
			if _, err := w.Write(data); err != nil {
				fmt.Fprintln(os.Stderr, "FIXTURE_ACCESS_RESPONSE_FAILED", err)
			}
		})
	}
	return &http.Server{Addr: "0.0.0.0:19090", Handler: mux, ReadHeaderTimeout: 2 * time.Second}
}

func origin() []*http.Server {
	var mu sync.Mutex
	count := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		sequence := count
		scheme, sni := "http", ""
		if r.TLS != nil {
			scheme, sni = "https", r.TLS.ServerName
		}
		observed := map[string]any{"sequence": sequence, "scheme": scheme, "sni": sni, "host": r.Host,
			"path": r.RequestURI, "method": r.Method, "peer": r.RemoteAddr, "headers": r.Header}
		file, err := os.OpenFile("/fixture/origin/observations.ndjson", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err == nil {
			err = errors.Join(json.NewEncoder(file).Encode(observed), file.Close())
		}
		mu.Unlock()
		if err != nil {
			respond(w, nil, err)
			return
		}
		w.Header().Set("X-Cache-Status", "HIT from L2:999")
		w.Header().Set("Via", "L2:999")
		w.Header().Set("X-CDN-L1", "999")
		w.Header().Set("X-CDN-Client-IP", "192.0.2.199")
		w.Header().Set("X-CDN-Request-Method", "TEST_ONLY_FAKE")
		w.Header().Set("X-CDN-Cache-Bypass", "1")
		w.Header().Set("Cache-Control", "public")
		if r.URL.Path == "/uncache" {
			w.Header().Set("Cache-Control", "no-store")
		}
		respond(w, observed, nil)
	})
	httpServer := &http.Server{Addr: "0.0.0.0:8080", Handler: handler, ReadHeaderTimeout: 2 * time.Second}
	tlsServer := &http.Server{Addr: "0.0.0.0:8443", Handler: handler, ReadHeaderTimeout: 2 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			panic(err)
		}
	}()
	go func() {
		if err := tlsServer.ListenAndServeTLS("/fixture/material/origin.pem", "/fixture/material/origin.key"); err != nil && !errors.Is(err, http.ErrServerClosed) {
			panic(err)
		}
	}()
	return []*http.Server{httpServer, tlsServer}
}

func prepare(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, prefix := range []string{"", "untrusted-"} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M406 " + prefix + "CA"},
			NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(72 * time.Hour), IsCA: true, BasicConstraintsValid: true,
			KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
		der, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
		if err != nil {
			return err
		}
		if err = state.AtomicWrite(filepath.Join(dir, prefix+"ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
			return err
		}
		for i, name := range []string{"site", "origin"} {
			leaf, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				return err
			}
			cert := &x509.Certificate{SerialNumber: big.NewInt(int64(i + 2)), Subject: pkix.Name{CommonName: "TEST ONLY M406 " + name},
				DNSNames: []string{name + ".test.invalid"}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
				KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
			der, err := x509.CreateCertificate(rand.Reader, cert, ca, &leaf.PublicKey, key)
			if err != nil {
				return err
			}
			private, err := x509.MarshalPKCS8PrivateKey(leaf)
			if err != nil {
				return err
			}
			if err = state.AtomicWrite(filepath.Join(dir, prefix+name+".pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
				return err
			}
			if err = state.AtomicWrite(filepath.Join(dir, prefix+name+".key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})); err != nil {
				return err
			}
		}
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err = state.AtomicWrite(filepath.Join(dir, "signing.key"), key); err != nil {
		return err
	}
	challenge := make([]byte, 32)
	if _, err = rand.Read(challenge); err != nil {
		return err
	}
	return state.AtomicWrite(filepath.Join(dir, "challenge"), challenge)
}

func run() error {
	if len(os.Args) == 3 && os.Args[1] == "recover-history" {
		return recoverHistory(os.Args[2])
	}
	if len(os.Args) == 3 && os.Args[1] == "verify-active-history" {
		return verifyActiveHistory(os.Args[2])
	}
	if len(os.Args) == 3 && os.Args[1] == "prepare" {
		return prepare(os.Args[2])
	}
	if len(os.Args) != 3 {
		return errors.New("usage: l2-fixture <input.json> <node-directory> | prepare <material-directory>")
	}
	var in input
	if err := json.Unmarshal(read(os.Args[1]), &in); err != nil {
		return err
	}
	dir := os.Args[2]
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var node *fixture
	var servers []*http.Server
	if in.Role == "origin" {
		servers = origin()
	} else {
		var err error
		node, err = openFixture(in, dir)
		if err != nil {
			// Nginx failures deliberately expose hashes in product errors; retain native output privately.
			for _, path := range []string{"error.log", "access.json", "stream.json"} {
				if data, e := os.ReadFile("/var/log/cdn-go/" + in.Role + "/" + path); e == nil {
					if err := state.AtomicWrite(filepath.Join(dir, "failed-"+path), data); err != nil {
						fmt.Fprintln(os.Stderr, "FIXTURE_FAILURE_LOG_WRITE_FAILED", err)
					}
				}
			}
			return err
		}
	}
	control := controller(in, dir, node)
	servers = append(servers, control)
	go func() {
		if err := control.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			panic(err)
		}
	}()
	fmt.Println("TEST ONLY M406 fixture ready:", in.Role)
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	<-stop.Done()
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	var result error
	for _, server := range servers {
		result = errors.Join(result, server.Shutdown(ctx))
	}
	if node != nil {
		result = errors.Join(result, node.runtime.Stop(ctx), node.setProbe(false), node.store.Close())
	}
	return result
}
func main() {
	if err := run(); err != nil {
		for index := 0; err != nil && index < 12; index++ {
			fmt.Fprintln(os.Stderr, err)
			err = errors.Unwrap(err)
		}
		os.Exit(1)
	}
}
