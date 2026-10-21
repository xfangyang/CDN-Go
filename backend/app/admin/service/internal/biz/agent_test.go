package biz

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"context"
	"crypto/ed25519"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type m302Registration struct{ err error }

func (r m302Registration) RegisterAgent(context.Context, *pb.RegisterRequest) (uint64, error) {
	return 9007199254740993, r.err
}

type m302Runtime struct {
	mu       sync.Mutex
	desired  uint64
	task     *pb.NodeTask
	err      error
	snapshot chan struct{}
}

func (r *m302Runtime) Credential(context.Context, uint64) ([]byte, error) { return nil, r.err }
func (r *m302Runtime) HeartbeatAgent(context.Context, uint64, *pb.HeartbeatRequest) error {
	return r.err
}
func (r *m302Runtime) DesiredVersion(context.Context, uint64) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snapshot != nil {
		select {
		case r.snapshot <- struct{}{}:
		default:
		}
	}
	return r.desired, r.err
}
func (r *m302Runtime) HasNodeTasks(context.Context, uint64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.task != nil, r.err
}
func (r *m302Runtime) ClaimNodeTask(context.Context, uint64) (*pb.NodeTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.task
	r.task = nil
	return v, r.err
}
func (r *m302Runtime) CompleteNodeTask(context.Context, uint64, *pb.TaskResultRequest) error {
	return r.err
}

type m302Wake struct{ channel chan struct{} }

func (w m302Wake) Watch(context.Context, uint64) (<-chan struct{}, func() error, error) {
	return w.channel, func() error { return nil }, nil
}
func (w m302Wake) Notify(context.Context, uint64) error { w.channel <- struct{}{}; return nil }
func TestM302RegistrationAndHeartbeatContracts(t *testing.T) {
	now := time.Now().UTC()
	u := &AgentRegistration{Repository: m302Registration{}, ConfigSigningPublicKey: make(ed25519.PublicKey, 32), Now: func() time.Time { return now }}
	req := &pb.RegisterRequest{InstallToken: strings.Repeat("A", 43), InstallationId: uuid.NewString(), RegistrationRequestId: uuid.NewString(), Credential: []byte(strings.Repeat("T", 32)), Hostname: "TEST-ONLY", MainIp: "192.0.2.30", Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", SupportedSchemaVersions: []uint32{1}}
	result, err := u.Register(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, uint64(9007199254740993), result.NodeId)
	require.Equal(t, uint32(15), result.HeartbeatIntervalSeconds)
	_, err = u.Register(t.Context(), nil)
	require.Error(t, err)
	u.ConfigSigningPublicKey = nil
	_, err = u.Register(t.Context(), req)
	require.Error(t, err)
	u.ConfigSigningPublicKey = make([]byte, 32)
	failure := errors.New("TEST ONLY persistence failure")
	u.Repository = m302Registration{failure}
	_, err = u.Register(t.Context(), req)
	require.ErrorIs(t, err, failure)
	runtime := &m302Runtime{desired: 3}
	hb := &AgentHeartbeat{Repository: runtime, Now: func() time.Time { return now }}
	metrics := &pb.HeartbeatRequest{AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", SupportedSchemaVersions: []uint32{1}, Metrics: &pb.Metrics{}}
	response, err := hb.Heartbeat(t.Context(), 1, metrics)
	require.NoError(t, err)
	require.Equal(t, uint64(3), response.DesiredVersion)
	_, err = hb.Heartbeat(t.Context(), 1, nil)
	require.Error(t, err)
	runtime.err = failure
	_, err = hb.Heartbeat(t.Context(), 1, metrics)
	require.ErrorIs(t, err, failure)
}
func TestM302LongPollWakesForVersionAndTask_U032(t *testing.T) {
	runtime := &m302Runtime{snapshot: make(chan struct{}, 1)}
	wake := m302Wake{make(chan struct{}, 1)}
	u := &NodeTasks{Repository: runtime, Wakeup: wake, Now: time.Now, Recheck: time.Hour}
	done := make(chan *pb.PollTasksResponse, 1)
	errs := make(chan error, 1)
	go func() {
		result, err := u.Poll(t.Context(), 1, &pb.PollTasksRequest{Wait: 25})
		done <- result
		errs <- err
	}()
	select {
	case <-runtime.snapshot:
	case <-time.After(time.Second):
		t.Fatal("long poll did not take its initial snapshot")
	}
	runtime.mu.Lock()
	runtime.desired = 3
	runtime.mu.Unlock()
	require.NoError(t, wake.Notify(t.Context(), 1))
	select {
	case result := <-done:
		require.NoError(t, <-errs)
		require.Equal(t, uint64(3), result.DesiredVersion)
		require.Empty(t, result.Tasks)
	case <-time.After(time.Second):
		t.Fatal("version readiness waited for the heartbeat or poll deadline")
	}
	runtime.mu.Lock()
	runtime.task = &pb.NodeTask{Id: 1, LeaseRevision: 2}
	runtime.mu.Unlock()
	response, err := u.Poll(t.Context(), 1, &pb.PollTasksRequest{Wait: 0, KnownVersion: 3})
	require.NoError(t, err)
	require.Len(t, response.Tasks, 1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = u.Poll(ctx, 1, &pb.PollTasksRequest{Wait: 25, KnownVersion: 3})
	require.ErrorIs(t, err, context.Canceled)
	_, err = u.Poll(t.Context(), 1, &pb.PollTasksRequest{Wait: 26})
	require.Error(t, err)
	require.Error(t, u.Result(t.Context(), 1, nil))
	require.NoError(t, u.Result(t.Context(), 1, &pb.TaskResultRequest{Id: 1, LeaseRevision: 2, ErrorCode: "UNSUPPORTED_TASK"}))
	require.Equal(t, 25*time.Second, agentproto.PollWait)
}
