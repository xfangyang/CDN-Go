//go:build integration && m306_review

package apply

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/metering"
	"cdn-go/agent/internal/metrics"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/registration"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/spool"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/usageproto"
)

type usageInput struct {
	MasterURL string `json:"master_url"`
	CAFile    string `json:"ca_file"`
	CASHA256  string `json:"ca_sha256"`
	Token     string `json:"install_token"`
}

func usageEngine(t *testing.T) (*Engine, *client.Client, *state.Identity) {
	t.Helper()
	raw, e := crypto.ReadPrivateFile("/fixture/auth.json", 65536)
	must(t, e)
	var input usageInput
	must(t, json.Unmarshal(raw, &input))
	cfg := config.Config{MasterURL: input.MasterURL, CAFile: input.CAFile, CASHA256: input.CASHA256, MainIP: "192.0.2.46", Root: "/fixture/final/agent", EdgeRoot: "/fixture/final/edge", OpenRestyBinary: "/runtime/cdn-openresty/bin/openresty"}
	store, e := state.Open(cfg.Root)
	must(t, e)
	t.Cleanup(func() { must(t, store.Close()) })
	identity, pending, e := store.Prepare(&pb.RegisterRequest{InstallToken: input.Token, MainIp: cfg.MainIP, Hostname: "TEST ONLY M306 native metering", Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY M306", OpenrestyVersion: "1.31.1.1", SupportedSchemaVersions: []uint32{1}}, false)
	must(t, e)
	httpClient, e := client.NewHTTP(cfg)
	must(t, e)
	t.Cleanup(httpClient.CloseIdleConnections)
	c := &client.Client{HTTP: httpClient, BaseURL: input.MasterURL, Now: time.Now}
	if pending != nil {
		must(t, registration.Register(t.Context(), store, identity, pending, c, func(e error) { t.Log(e) }))
		input.Token = ""
		raw, e = json.Marshal(input)
		must(t, e)
		must(t, state.AtomicWrite("/fixture/auth.json", raw))
	}
	credential, e := store.Credential()
	must(t, e)
	t.Cleanup(func() { clear(credential) })
	c.NodeID = identity.NodeID
	c.Credential = credential
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x54}, 32)) // TEST ONLY isolated configuration signer.
	source := &luaSource{testSource: &testSource{key: key}}
	engine, e := New(cfg, store, identity, source)
	must(t, e)
	engine.Runtime = OpenResty{Binary: cfg.OpenRestyBinary, EdgeRoot: cfg.EdgeRoot}
	engine.Probe = probe.Check
	return engine, c, identity
}

// M3-06 / R-USE-01 / U-044: actual Lua -> fsync -> SIGKILL -> same identity ->
// TLS/HMAC master (real PG), including a deliberately lost committed response.
func TestM306RealUsageHandoff(t *testing.T) {
	if os.Getenv("CDN_M304_LINUX") != "1" {
		t.Fatal("run from the M3-06 master integration fixture")
	}
	e, c, identity := usageEngine(t)
	base := render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"}
	cert, key, _ := certificate(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("TEST ONLY M306 origin")) }))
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
				b := make([]byte, 9)
				if _, err := io.ReadFull(conn, b); err == nil {
					_, _ = conn.Write([]byte("pong-m306"))
				}
			}()
		}
	}()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	must(t, err)
	defer udp.Close()
	go func() {
		for {
			b := make([]byte, 32)
			_, addr, err := udp.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = udp.WriteTo([]byte("pong-m306"), addr)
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
	e.Renderer = luaFixture{base: base, cert: cert, key: key, origin: origin.URL, tcp: tcp.Addr().String(), udp: udp.LocalAddr().String()}
	must(t, e.Recover(t.Context()))
	must(t, e.Apply(t.Context(), 1))
	run := e.Runtime.(OpenResty)
	defer func() { must(t, run.Stop(context.Background())) }()
	sample := metrics.New()
	for i := 0; i < 2; i++ {
		m, err := sample.Collect(t.Context(), "/fixture")
		must(t, err)
		_, err = c.Heartbeat(t.Context(), &pb.HeartbeatRequest{AppliedVersion: e.Current(), AgentVersion: "TEST ONLY M306", OpenrestyVersion: "1.31.1.1", SupportedSchemaVersions: []uint32{1}, Metrics: m})
		must(t, err)
	}
	if time.Now().Second() > 50 {
		time.Sleep(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)))
	}
	h := &http.Client{Timeout: 4 * time.Second}
	defer h.CloseIdleConnections()
	for _, item := range []struct {
		host, path string
		status     int
	}{{"a.test.invalid", "/", 200}, {"a.test.invalid", "/blocked", 403}, {"b.test.invalid", "/", 200}, {"locked.test.invalid", "/", 403}, {"unconfigured.invalid", "/", 404}} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1"+item.path, nil)
		must(t, err)
		req.Host = item.host
		response, err := h.Do(req)
		must(t, err)
		_, err = io.Copy(io.Discard, response.Body)
		must(t, err)
		must(t, response.Body.Close())
		if response.StatusCode != item.status {
			t.Fatalf("controlled request status %d, want %d", response.StatusCode, item.status)
		}
	}
	for _, network := range []string{"tcp", "udp"} {
		port := "18082"
		if network == "udp" {
			port = "18083"
		}
		conn, err := net.DialTimeout(network, "127.0.0.1:"+port, 3*time.Second)
		must(t, err)
		must(t, conn.SetDeadline(time.Now().Add(3*time.Second)))
		_, err = conn.Write([]byte("ping-m306"))
		must(t, err)
		b := make([]byte, 9)
		_, err = io.ReadFull(conn, b)
		must(t, err)
		if string(b) != "pong-m306" {
			t.Fatal("controlled stream payload mismatch")
		}
		must(t, conn.Close())
	}
	time.Sleep(1200 * time.Millisecond) // real UDP session timeout, not one count per datagram.
	minute := time.Now().UTC().Truncate(time.Minute).Unix()
	time.Sleep(time.Until(time.Unix(minute+60, 0).Add(100 * time.Millisecond)))
	local := &metering.LocalSource{Directory: filepath.Join(e.EdgeRoot, "run")}
	allRows := []usageproto.Row{}
	for _, kind := range []string{"site", "stream"} {
		r, _, err := local.Snapshot(t.Context(), kind, minute)
		must(t, err)
		allRows = append(allRows, r...)
	}
	raw, err := json.Marshal(struct {
		NodeID         uint64 `json:"node_id"`
		InstallationID string `json:"installation_id"`
		Minute         int64  `json:"minute"`
	}{identity.NodeID, identity.InstallationID, minute})
	must(t, err)
	must(t, state.AtomicWrite("/fixture/spool-identity.json", raw))
	child := exec.CommandContext(t.Context(), "/fixture/apply.test", "-test.run=^TestM306SpoolCrashProcess$", "-test.v")
	child.Env = append(os.Environ(), "CDN_M306_CRASH_HELPER=1")
	var childOutput bytes.Buffer
	child.Stdout = &childOutput
	child.Stderr = &childOutput
	must(t, child.Start())
	ready := false
	for until := time.Now().Add(8 * time.Second); time.Now().Before(until); {
		if _, err := os.Stat("/fixture/crash-ready"); err == nil {
			ready = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatalf("spool crash point not reached: %s", childOutput.String())
	}
	must(t, child.Process.Kill())
	err = child.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.Success() {
		t.Fatal("real SIGKILL not observed", err)
	}
	sp, err := spool.Open("/fixture/final/agent/usage-spool", identity.NodeID, identity.InstallationID)
	must(t, err)
	batches, err := sp.Load()
	must(t, err)
	if len(batches) == 0 {
		t.Fatal("fsynced snapshot missing after SIGKILL")
	}
	worker := &metering.Worker{Source: local, Spool: sp, Reporter: c, Now: time.Now, Report: func(err error) { t.Log(err) }}
	if err = worker.Once(t.Context()); err == nil {
		t.Fatal("the master's intentionally lost commit acknowledgement was not observed")
	}
	// Reopen the original spool; don't rebuild its identity or request rows.
	sp, err = spool.Open(sp.Directory, identity.NodeID, identity.InstallationID)
	must(t, err)
	worker.Spool = sp
	batches, err = sp.Load()
	must(t, err)
	if len(batches) == 0 {
		t.Fatal("lost commit acknowledgement removed the pending snapshot")
	}
	rows := allRows
	if len(rows) != 5 {
		t.Fatalf("real expected five resource minutes, got %d", len(rows))
	}
	for _, row := range rows {
		if row.ResourceID == "1" && (row.Requests != 2 || row.Blocked != 1 || row.BodyBytesOut == 0 || row.BytesOut <= row.BodyBytesOut) {
			t.Fatal("normal and non-billable HTTP totals are wrong")
		}
		if row.ResourceID == "4" && (row.BodyBytesOut != 0 || row.Blocked != 1) {
			t.Fatal("disabled site was billed")
		}
		if row.ResourceType == "stream" && (row.Requests != 1 || row.BodyBytesOut != 9) {
			t.Fatal("real stream accounting mismatch")
		}
	}
	must(t, worker.Once(t.Context()))
	pending, err := sp.Load()
	must(t, err)
	if len(pending) != 0 {
		t.Fatal("confirmed spool still pending")
	}
	for _, kind := range []string{"site", "stream"} {
		minutes, err := local.Minutes(t.Context(), kind)
		must(t, err)
		for _, m := range minutes {
			if m == minute {
				t.Fatal("confirmed shared minute was recollected")
			}
		}
	}
	must(t, state.PrivateDirectory("/fixture/result"))
	raw, err = json.MarshalIndent(rows, "", "  ")
	must(t, err)
	must(t, state.AtomicWrite("/fixture/result/metering.json", raw))
	e.Renderer = base
	must(t, e.Apply(t.Context(), 2)) // final empty production policy, no live fixture origins.
	must(t, state.AtomicWrite("/fixture/result/SUCCESS", []byte("real Lua + SIGKILL + original spool + TLS/HMAC + PG acknowledgement passed\n")))
	t.Log("Real native metering: five HTTP/TCP/UDP resource minutes, actual SIGKILL, lost committed response and exact retry passed")
}

func TestM306SpoolCrashProcess(t *testing.T) {
	if os.Getenv("CDN_M306_CRASH_HELPER") != "1" {
		t.Skip("only used by the explicit SIGKILL fixture")
	}
	raw, err := crypto.ReadPrivateFile("/fixture/spool-identity.json", 4096)
	must(t, err)
	var id struct {
		NodeID         uint64 `json:"node_id"`
		InstallationID string `json:"installation_id"`
		Minute         int64  `json:"minute"`
	}
	must(t, json.Unmarshal(raw, &id))
	sp, err := spool.Open("/fixture/final/agent/usage-spool", id.NodeID, id.InstallationID)
	must(t, err)
	sp.Write = func(path string, data []byte) error {
		if err := state.AtomicWrite(path, data); err != nil {
			return err
		}
		if err := state.AtomicWrite("/fixture/crash-ready", []byte("fsync complete; no shared release yet")); err != nil {
			return err
		}
		select {}
	}
	worker := &metering.Worker{Source: &m306CrashSource{LocalSource: &metering.LocalSource{Directory: "/fixture/final/edge/run"}, minute: id.Minute}, Spool: sp, Now: time.Now}
	must(t, worker.Once(t.Context()))
	t.Fatal("SIGKILL fixture returned unexpectedly")
}

type m306CrashSource struct {
	*metering.LocalSource
	minute int64
}

func (s *m306CrashSource) Minutes(_ context.Context, kind string) ([]int64, error) {
	if kind == "site" {
		return []int64{s.minute}, nil
	}
	return nil, nil
}

// Explicit retained replay: original identity and v2 with network disabled.
func TestM306RetainedRuntimeReuse(t *testing.T) {
	if os.Getenv("CDN_M306_REUSE") != "1" {
		t.Skip("explicit retained reuse only")
	}
	if _, err := os.Stat("/fixture/result/SUCCESS"); err != nil {
		t.Fatal("passing runtime dataset required", err)
	}
	e, _, identity := usageEngine(t)
	source := e.Source.(*luaSource)
	source.downloadError = errors.New("TEST ONLY master offline")
	must(t, e.Recover(t.Context()))
	run := e.Runtime.(OpenResty)
	defer func() { must(t, run.Stop(context.Background())) }()
	if identity.NodeID != 1 || identity.AppliedVersion != 2 || e.Current() != 2 {
		t.Fatal("retained identity/version changed")
	}
	_, plan, err := e.load(2)
	must(t, err)
	must(t, probe.Check(t.Context(), plan))
	sourceIPC := &metering.LocalSource{Directory: filepath.Join(e.EdgeRoot, "run")}
	_, err = sourceIPC.Minutes(t.Context(), "site")
	must(t, err)
	_, err = sourceIPC.Minutes(t.Context(), "stream")
	must(t, err)
	sp, err := spool.Open("/fixture/final/agent/usage-spool", identity.NodeID, identity.InstallationID)
	must(t, err)
	keys, err := sp.Keys()
	must(t, err)
	if len(keys) != 0 {
		t.Fatal("retained confirmed dataset has pending rows")
	}
	worker := &metering.Worker{Source: sourceIPC, Spool: sp, Now: time.Now}
	must(t, worker.Once(t.Context()))
	t.Log("original registered identity and final v2 recovered offline; HTTP 404, TLS rejection, private HTTP/Stream IPC and empty collection round passed")
}
