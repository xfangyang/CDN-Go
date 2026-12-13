//go:build integration

package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/metering"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/spool"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/usageproto"

	"google.golang.org/protobuf/proto"
)

// U-082: real HTTP and Stream workers share a package's activity, including
// two sites in that package. Completed bytes survive the actual WAL release.
func TestM509RealPackageActivity(t *testing.T) {
	if launchLinux(t, t.Name()) {
		return
	}
	// The Docker Desktop host bind mount cannot chmod listening Unix sockets.
	e, source, _ := newEngineAt(t, t.TempDir())
	source.nginx = map[string]json.RawMessage{"worker_processes": json.RawMessage("2")}
	run := OpenResty{Binary: "/runtime/cdn-openresty/bin/openresty", EdgeRoot: e.EdgeRoot}
	e.Runtime, e.Probe = run, probe.Check
	defer func() { must(t, run.Stop(context.Background())) }()
	t.Cleanup(func() {
		if t.Failed() {
			if raw, err := os.ReadFile("/var/log/cdn-go/error.log"); err == nil {
				if err = os.WriteFile("/fixture/m509-error.log", raw, 0600); err != nil {
					t.Log("could not retain native error log:", err)
				}
			}
		}
	})

	entered := make(chan struct{}, 3)
	finish, finishRollback := make(chan struct{}), make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		release := finish
		if r.URL.Query().Has("rollback") {
			release = finishRollback
		}
		entered <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-release:
			_, _ = io.WriteString(w, "TEST ONLY package monitoring")
		}
	}))
	defer origin.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer tcp.Close()
	tcpResult := make(chan error, 1)
	go func() {
		conn, err := tcp.Accept()
		if err != nil {
			tcpResult <- err
			return
		}
		defer conn.Close()
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			tcpResult <- ctx.Err()
		case <-finish:
			_, err = io.WriteString(conn, "TEST ONLY stream")
			tcpResult <- err
		}
	}()

	cert, key, _ := certificate(t)
	e.Renderer = luaFixture{
		base: render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: "/runtime/cdn-openresty"},
		cert: cert, key: key, origin: origin.URL, tcp: tcp.Addr().String(), udp: tcp.Addr().String(),
		// This test makes no cache requests. Rosetta masks nginx's cache
		// helper titles in /proc, so avoid those helpers in this fixture.
		disableCache: true,
	}
	must(t, e.Recover(ctx))
	must(t, e.Apply(ctx, 1))
	local := &metering.LocalSource{Directory: filepath.Join(e.EdgeRoot, "run")}
	initial := waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool { return packageConnections(a, 0) })
	if len(initial.TrafficMinutes) != 0 {
		t.Fatal("a partial startup minute was presented as complete")
	}

	// Begin in a whole observed UTC minute, leaving the observer time to start.
	minute := time.Now().UTC().Add(3 * time.Second).Truncate(time.Minute).Add(time.Minute)
	waitPackageTime(t, minute)
	h := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	defer h.CloseIdleConnections()
	request := func(host, path string) <-chan error {
		done := make(chan error, 1)
		go func() {
			req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1"+path, nil)
			if err != nil {
				done <- err
				return
			}
			req.Host = host
			reply, err := h.Do(req)
			if err == nil {
				_, readErr := io.Copy(io.Discard, reply.Body)
				err = errors.Join(readErr, reply.Body.Close())
				if reply.StatusCode != http.StatusOK {
					err = errors.Join(err, fmt.Errorf("HTTP status %d", reply.StatusCode))
				}
			}
			done <- err
		}()
		return done
	}
	waitOrigin := func() {
		t.Helper()
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("held request or session did not reach its origin")
		}
	}
	siteA, siteB := request("a.test.invalid", "/origin"), request("wild.test.invalid", "/origin")
	conn, err := net.DialTimeout("tcp", "127.0.0.1:18082", 3*time.Second)
	must(t, err)
	defer conn.Close()
	must(t, conn.SetDeadline(time.Now().Add(15*time.Second)))
	for range 3 {
		waitOrigin()
	}
	active := waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool { return packageConnections(a, 3) })
	verifyPackageHeartbeat(t, e, active)
	close(finish)
	must(t, <-siteA)
	must(t, <-siteB)
	raw, err := io.ReadAll(conn)
	must(t, err)
	if string(raw) != "TEST ONLY stream" {
		t.Fatalf("unexpected Stream response length %d", len(raw))
	}
	must(t, <-tcpResult)
	waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool { return packageConnections(a, 0) })
	if time.Now().After(minute.Add(time.Minute)) {
		t.Fatal("fixture requests failed to complete in the selected minute")
	}

	waitPackageTime(t, minute.Add(time.Minute+100*time.Millisecond))
	identity, err := e.Store.Load()
	must(t, err)
	wal, err := spool.Open(filepath.Join(e.EdgeRoot, "usage-spool"), identity.NodeID, identity.InstallationID)
	must(t, err)
	var reported packageUsageRecorder
	meter := &metering.Worker{Source: local, Spool: wal, Reporter: &reported, Now: time.Now}
	// The production worker retries on its next tick when a worker's log phase
	// still holds the sealed minute ("writers active"); do the same here.
	deadline := time.Now().Add(10 * time.Second)
	for {
		err = meter.Once(ctx)
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	must(t, err)
	keys, err := wal.Keys()
	must(t, err)
	if len(keys) != 0 {
		t.Fatal("acknowledged usage remained in the WAL", keys)
	}
	var wantBytes uint64
	covered := map[string]bool{"site:1": false, "site:3": false, "stream:10": false}
	for _, row := range reported.rows {
		key := row.ResourceType + ":" + strconv.FormatUint(row.ResourceId, 10)
		// A retried handoff may report a row again; count each resource once.
		if done, ok := covered[key]; ok && !done && row.Minute.AsTime().Equal(minute) && row.BytesOut > 0 {
			covered[key] = true
			wantBytes += row.BytesOut
		}
	}
	for key, found := range covered {
		if !found {
			t.Fatalf("billing handoff omitted completed resource %s", key)
		}
	}
	completed := waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool {
		return len(packageMinuteBytes(a, minute)) == 2
	})
	bytes := packageMinuteBytes(completed, minute)
	if bytes[1] != wantBytes || bytes[2] != 0 {
		t.Fatalf("completed package bytes after usage release = %v, want %d and explicit zero", bytes, wantBytes)
	}

	// A still-open old worker request is attributed to its original package
	// during rollback, but the replaced same-version minute receipt is gone.
	held := request("a.test.invalid", "/origin?rollback=1")
	waitOrigin()
	waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool { return packageConnections(a, 1) })
	injected := errors.New("TEST ONLY rollback after real new-generation probe")
	reachedInjected := false
	e.Probe = func(ctx context.Context, p render.Plan) error {
		if err := probe.Check(ctx, p); err != nil {
			return err
		}
		if p.Version == 2 {
			reachedInjected = true
			return injected
		}
		return nil
	}
	// The final probe attempt can hit the deadline after an earlier attempt
	// reached the injected error. Require a real successful probe of version 2
	// and the engine's rollback failure code independently.
	err = e.Apply(ctx, 2)
	var failure *Failure
	if !reachedInjected || !errors.As(err, &failure) || failure.Code != "CONFIG_PROBE_FAILED" {
		t.Fatalf("the real new generation did not reach the injected rollback (probe reached: %t): %v", reachedInjected, err)
	}
	if version, digest := e.AppliedIdentity(); version != 1 || digest != initial.ConfigSha256 {
		t.Fatal("rollback did not preserve the verified applied identity", version, digest)
	}
	recovered := waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool { return packageConnections(a, 1) })
	if len(packageMinuteBytes(recovered, minute)) != 0 {
		t.Fatal("rollback presented old activation's minute as fresh evidence")
	}
	close(finishRollback)
	must(t, <-held)
	waitPackageActivity(t, e, local, func(a *pb.PackageActivity) bool { return packageConnections(a, 0) })
}

func waitPackageTime(t *testing.T, at time.Time) {
	t.Helper()
	timer := time.NewTimer(time.Until(at))
	defer timer.Stop()
	select {
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	case <-timer.C:
	}
}

func waitPackageActivity(t *testing.T, e *Engine, local *metering.LocalSource, ready func(*pb.PackageActivity) bool) *pb.PackageActivity {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		version, digest := e.AppliedIdentity()
		sampleCtx, stop := context.WithTimeout(t.Context(), 750*time.Millisecond)
		activity, err := local.PackageActivity(sampleCtx, version, digest)
		stop()
		if err == nil && activity != nil && ready(activity) {
			return activity
		}
		select {
		case <-ctx.Done():
			t.Fatalf("expected package activity did not arrive for applied version %d: %v, %v", version, activity, err)
		case <-tick.C:
		}
	}
}

func packageConnections(a *pb.PackageActivity, active uint64) bool {
	if len(a.Connections) != 2 || a.SampledAt == nil {
		return false
	}
	one, two := a.Connections[0], a.Connections[1]
	return one.UserPackageId == 1 && one.Connections != nil && one.GetConnections() == active &&
		two.UserPackageId == 2 && two.Connections != nil && two.GetConnections() == 0
}

func packageMinuteBytes(a *pb.PackageActivity, minute time.Time) map[uint64]uint64 {
	rows := make(map[uint64]uint64)
	for _, row := range a.TrafficMinutes {
		if row.BytesOut != nil && row.Minute.AsTime().Equal(minute) {
			rows[row.UserPackageId] = row.GetBytesOut()
		}
	}
	return rows
}

type packageUsageRecorder struct{ rows []*pb.UsageMinute }

func (r *packageUsageRecorder) Usage(_ context.Context, req *pb.UsageRequest) (*pb.UsageResponse, error) {
	r.rows = append(r.rows, req.Minutes...)
	digest, err := usageproto.Digest(req)
	return &pb.UsageResponse{Sha256: digest}, err
}

type packageHeartbeatNonce struct{ claimed atomic.Bool }

func (n *packageHeartbeatNonce) Claim(context.Context, uint64, string, time.Duration) (bool, error) {
	return !n.claimed.Swap(true), nil
}

func verifyPackageHeartbeat(t *testing.T, e *Engine, sample *pb.PackageActivity) {
	t.Helper()
	credential, err := e.Store.Credential()
	must(t, err)
	defer clear(credential)
	var nonce packageHeartbeatNonce
	received := make(chan *pb.HeartbeatRequest, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := agentproto.ParseID(r.Header.Get(agentproto.HeaderNodeID))
		if err != nil || id != e.NodeID || r.URL.Path != "/agent/v1/heartbeat" {
			http.Error(w, "unexpected heartbeat identity", http.StatusUnauthorized)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, agentproto.MaxBodyBytes+1))
		request := agentproto.Request{
			NodeID: id, Method: r.Method, Path: r.URL.EscapedPath(), Body: raw,
			Timestamp: r.Header.Get(agentproto.HeaderTimestamp),
			Nonce:     r.Header.Get(agentproto.HeaderNonce),
			Signature: r.Header.Get(agentproto.HeaderSignature),
		}
		if err != nil || agentproto.Verify(r.Context(), request, credential, time.Now(), &nonce) != nil {
			http.Error(w, "heartbeat authentication failed", http.StatusUnauthorized)
			return
		}
		body := new(pb.HeartbeatRequest)
		if err := agentproto.Decode(raw, body); err != nil {
			http.Error(w, "heartbeat body invalid", http.StatusBadRequest)
			return
		}
		received <- body
		_, _ = io.WriteString(w, "{}")
	}))
	defer server.Close()
	c := &client.Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: e.NodeID, Credential: credential, Now: time.Now}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err = c.Heartbeat(ctx, &pb.HeartbeatRequest{AppliedVersion: e.Current(), PackageActivity: sample})
	must(t, err)
	body := <-received
	if body.AppliedVersion != e.Current() || !proto.Equal(body.PackageActivity, sample) {
		t.Fatal("authenticated heartbeat lost the runtime's exact evidence")
	}
}
