package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/monitor/internal/config"
	"cdn-go/monitor/internal/state"
	"cdn-go/pkg/monitorproto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type replayStore struct {
	mu   sync.Mutex
	seen map[string]bool
}

// U-064: bootstrap persists the original registration intent before any transport is constructed.
func TestM405PrepareOnlyPersistsWithoutNetwork(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	cfg := config.Config{MasterURL: "https://unreachable.example.invalid", Root: filepath.Join(root, "monitor"), CAFile: filepath.Join(root, "intentionally-absent-ca"), CASHA256: string(bytes.Repeat([]byte{'a'}, 64)), HeartbeatIntervalSeconds: 10, PollIntervalSeconds: 2, RequestTimeoutMS: 500, Concurrency: 1}
	a := &App{Config: cfg, Version: "1.0.0-test-only", PrepareOnly: true, Token: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xFA}, 32)), Capability: func() error { return nil }}
	if e = a.Run(t.Context()); e != nil {
		t.Fatal(e)
	}
	s, e := state.Open(cfg.Root)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.Current.PointID != 0 || len(s.Current.Register) == 0 {
		t.Fatal("registration intent was not durable")
	}
}

func (s *replayStore) Claim(_ context.Context, id uint64, nonce string, _ time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := monitorproto.NonceKey(id, nonce)
	if s.seen[key] {
		return false, nil
	}
	s.seen[key] = true
	return true, nil
}

// U-063/U-064/§10.12: real TLS/HMAC, lost acknowledgement and process restart preserve the exact original result.
func TestM405ProcessRestartReplaysPendingWithoutReprobe(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	runtime := &pb.RuntimeParameters{HeartbeatIntervalSeconds: 1, PollIntervalSeconds: 1, RequestTimeoutMs: 500, Concurrency: 2}
	assignment := &pb.Assignment{TargetId: 9007199254740993, RoundId: 9, TargetVersion: 1, PolicyVersion: 2, AssignmentVersion: 3, Ip: "127.0.0.1", Protocol: "PING", TimeoutMs: 100, Deadline: timestamppb.New(time.Now().Add(time.Minute))}
	var credential []byte
	var registrations, checks, submissions atomic.Int32
	var first *pb.ResultsRequest
	acknowledged := make(chan struct{}, 2)
	received := make(chan struct{}, 2)
	nonces := &replayStore{seen: map[string]bool{}}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		defer clear(raw)
		write := func(value proto.Message) {
			b, e := monitorproto.Encode(value)
			if e != nil {
				t.Error(e)
				w.WriteHeader(500)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(b)
		}
		if r.URL.Path == "/monitor/v1/register" {
			q := new(pb.RegisterRequest)
			if monitorproto.Decode(raw, q) != nil || monitorproto.ValidateRegister(q) != nil {
				t.Error("invalid registration")
				w.WriteHeader(400)
				return
			}
			credential = bytes.Clone(q.Credential)
			registrations.Add(1)
			write(&pb.RegisterResponse{PointId: 7, Runtime: runtime, ServerTime: timestamppb.Now()})
			return
		}
		id, e := monitorproto.ParseID(r.Header.Get(monitorproto.HeaderPointID))
		if e != nil {
			t.Error(e)
			w.WriteHeader(401)
			return
		}
		if e = monitorproto.Verify(r.Context(), monitorproto.Request{Method: r.Method, Path: r.URL.EscapedPath(), PointID: id, Timestamp: r.Header.Get(monitorproto.HeaderTimestamp), Nonce: r.Header.Get(monitorproto.HeaderNonce), Signature: r.Header.Get(monitorproto.HeaderSignature), Body: raw}, credential, time.Now(), nonces); e != nil {
			t.Error(e)
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("X-Node-Id") != "" {
			t.Error("monitor impersonated Agent")
		}
		switch r.URL.Path {
		case "/monitor/v1/heartbeat":
			write(&pb.HeartbeatResponse{Runtime: runtime, ServerTime: timestamppb.Now()})
		case "/monitor/v1/targets":
			write(&pb.TargetsResponse{ServerTime: timestamppb.Now(), Assignments: []*pb.Assignment{assignment}})
		case "/monitor/v1/results":
			q := new(pb.ResultsRequest)
			if monitorproto.Decode(raw, q) != nil {
				t.Error("invalid result")
			}
			n := submissions.Add(1)
			if n == 1 {
				first = proto.Clone(q).(*pb.ResultsRequest)
				w.WriteHeader(503)
				received <- struct{}{}
				return
			}
			if !proto.Equal(first, q) {
				t.Error("retry changed original checked_at/result/assignment")
			}
			digest, e := monitorproto.ResultDigest(q)
			if e != nil {
				t.Error(e)
			}
			write(&pb.ResultsResponse{Sha256: digest, Receipts: []*pb.ResultReceipt{{TargetId: assignment.TargetId, RoundId: assignment.RoundId, Status: "DUPLICATE"}}})
			acknowledged <- struct{}{}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	cfg := config.Config{MasterURL: s.URL, Root: filepath.Join(root, "monitor"), CAFile: filepath.Join(root, "fake-ca"), CASHA256: strconv.FormatUint(0, 16) + string(bytes.Repeat([]byte{'a'}, 63)), HeartbeatIntervalSeconds: 1, PollIntervalSeconds: 1, RequestTimeoutMS: 500, Concurrency: 2}
	newApp := func() *App {
		return &App{Config: cfg, Version: "1.0.0-test-only", HTTP: s.Client(), Capability: func() error { return nil }, Check: func(_ context.Context, a *pb.Assignment) *pb.ProbeResult {
			checks.Add(1)
			return &pb.ProbeResult{TargetId: a.TargetId, RoundId: a.RoundId, TargetVersion: a.TargetVersion, PolicyVersion: a.PolicyVersion, AssignmentVersion: a.AssignmentVersion, Success: true, CheckedAt: timestamppb.Now()}
		}}
	}
	run := func(a *App) (context.CancelFunc, <-chan error) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- a.Run(ctx) }()
		return cancel, done
	}
	a := newApp()
	a.Token = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xFA}, 32))
	cancel, done := run(a)
	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("first report absent")
	}
	cancel()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	saved, e := state.Open(cfg.Root)
	if e != nil {
		t.Fatal(e)
	}
	if len(saved.Batch().Results) != 1 {
		t.Fatal("lost-response result not durable")
	}
	saved.Close()
	cancel, done = run(newApp())
	select {
	case <-acknowledged:
	case <-time.After(5 * time.Second):
		t.Fatal("retry absent")
	}
	time.Sleep(50 * time.Millisecond)
	cancel()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if checks.Load() != 1 || registrations.Load() != 1 {
		t.Fatalf("reprobe/reregister: %d %d", checks.Load(), registrations.Load())
	}
	saved, e = state.Open(cfg.Root)
	if e != nil {
		t.Fatal(e)
	}
	defer saved.Close()
	if len(saved.Batch().Results) != 0 || !saved.Seen(assignment) {
		t.Fatal("receipt not durable")
	}
}
