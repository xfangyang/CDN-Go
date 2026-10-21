package agentproto

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type testNonces struct {
	seen    map[string]bool
	failure error
	claims  int
}

func (s *testNonces) Claim(_ context.Context, id uint64, nonce string, ttl time.Duration) (bool, error) {
	if s.failure != nil {
		return false, s.failure
	}
	if ttl != 10*time.Minute {
		return false, errors.New("TEST ONLY wrong TTL")
	}
	key := nonce + string(rune(id))
	s.claims++
	prior := s.seen[key]
	s.seen[key] = true
	return !prior, nil
}
func TestM302HMACRawBytesBoundariesAndReplay_R_AGENT_01(t *testing.T) {
	// Independent Python hmac/hashlib reference with an obviously fake 32-byte key.
	key := []byte("TEST-ONLY-AGENT-KEY-000000000000")
	request := Request{NodeID: 9007199254740993, Method: "POST", Path: "/agent/v1/heartbeat", Timestamp: "1800000000", Nonce: "0123456789abcdef0123456789abcdef", Body: []byte(`{"applied_version":"3"}`)}
	signature, err := Sign(request, key)
	require.NoError(t, err)
	require.Equal(t, "12d9a1abd920589e3360a698617dae1342b05f023ca6e484db8b9608d4296eb2", signature)
	request.Signature = signature
	now := time.Unix(1800000000, 0)
	cache := &testNonces{seen: map[string]bool{}}
	require.NoError(t, Verify(t.Context(), request, key, now.Add(300*time.Second), cache))
	require.ErrorIs(t, Verify(t.Context(), request, key, now, cache), ErrReplay)
	for _, delta := range []time.Duration{301 * time.Second, -301 * time.Second} {
		require.ErrorIs(t, Verify(t.Context(), request, key, now.Add(delta), &testNonces{seen: map[string]bool{}}), ErrTimestamp)
	}
	require.NoError(t, Verify(t.Context(), request, key, now.Add(-300*time.Second), &testNonces{seen: map[string]bool{}}))
	for _, alter := range []func(*Request){func(r *Request) { r.Body = append([]byte{}, r.Body...); r.Body = append(r.Body, ' ') }, func(r *Request) { r.Path = "/agent/v1/tasks" }, func(r *Request) { r.Method = "GET" }} {
		changed := request
		alter(&changed)
		require.ErrorIs(t, Verify(t.Context(), changed, key, now, cache), ErrSignature)
	}
	changed := request
	changed.NodeID++
	require.Error(t, Verify(t.Context(), changed, []byte(strings.Repeat("z", 32)), now, cache), "a node header does not select another node's key")
	require.ErrorIs(t, Verify(t.Context(), request, key, now, nil), ErrNonceStore)
	require.ErrorIs(t, Verify(t.Context(), request, key, now, &testNonces{failure: errors.New("TEST ONLY Redis unavailable")}), ErrNonceStore)
	for _, path := range []string{"https://test.invalid/agent/v1/tasks", "/agent/v1/tasks?wait=25", "/agent/v1/tasks#x", "//agent/v1/tasks", "/api/admin/v1/nodes"} {
		changed := request
		changed.Path = path
		_, err = Sign(changed, key)
		require.Error(t, err)
	}
	_, err = Sign(request, key[:31])
	require.Error(t, err)
	_, err = ParseID("01")
	require.Error(t, err)
	_, err = ParseID("18446744073709551615")
	require.Error(t, err)
	n, err := NewNonce()
	require.NoError(t, err)
	require.Len(t, n, 32)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, Verify(ctx, request, key, now, cache), context.Canceled)
}
func TestM302ExplicitMainIPAndMetadata_U040(t *testing.T) {
	r := &pb.RegisterRequest{InstallToken: strings.Repeat("A", 43), InstallationId: uuid.NewString(), RegistrationRequestId: uuid.NewString(), Credential: []byte(strings.Repeat("T", 32)), Hostname: "TEST-ONLY-node", MainIp: "192.0.2.30", Ips: []string{"10.0.0.2", "127.0.0.1", "2001:db8::1"}, Os: "linux", Arch: "amd64", AgentVersion: "0.0.0-test-only", OpenrestyVersion: "1.27.1.2", SupportedSchemaVersions: []uint32{1}}
	require.NoError(t, ValidateRegister(r), "explicit NAT/EIP need not occur in local interfaces")
	r.MainIp = "10.0.0.3"
	require.NoError(t, ValidateRegister(r), "private IPv4 is supported")
	for _, ip := range []string{"", "0.0.0.0", "127.0.0.1", "169.254.1.2", "224.0.0.1", "255.255.255.255", "::ffff:192.0.2.1", "2001:db8::1", " 192.0.2.1"} {
		r.MainIp = ip
		require.Error(t, ValidateRegister(r))
	}
	r.MainIp = "192.0.2.30"
	r.Ips = append(r.Ips, r.Ips[0])
	require.Error(t, ValidateRegister(r))
	r.Ips = r.Ips[:len(r.Ips)-1]
	r.Capabilities = []string{"geo.region", "geo.region"}
	require.Error(t, ValidateRegister(r))
	r.Capabilities = []string{"geo.region"}
	require.NoError(t, ValidateRegister(r))
	// U-040 reports all discovered addresses, including nodes with many aliases; the HTTP body stays bounded.
	r.Ips = nil
	for i := 1; i <= 256; i++ {
		r.Ips = append(r.Ips, fmt.Sprintf("2001:db8::%x", i))
	}
	require.NoError(t, ValidateRegister(r))
	raw, err := Encode(&pb.RegisterResponse{NodeId: 9007199254740993})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"node_id":"9007199254740993"`)
	require.Error(t, Decode([]byte(`{"node_id":"1","nodeId":"2"}`), new(pb.RegisterResponse)))
	require.Error(t, Decode([]byte(`{"other":true}`), new(pb.RegisterResponse)))
	r.Redact()
	require.Empty(t, r.Credential)
	require.Empty(t, r.InstallToken)
}
func TestM302MetricsAndTaskResults(t *testing.T) {
	request := &pb.HeartbeatRequest{SupportedSchemaVersions: []uint32{1}, AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", Metrics: &pb.Metrics{CpuPercent: 20, LoadOne: 1, MemoryTotalBytes: 100, MemoryUsedBytes: 50, DiskTotalBytes: 100, DiskUsedBytes: 50}}
	require.NoError(t, ValidateHeartbeat(request))
	request.Metrics.CpuPercent = math.NaN()
	require.Error(t, ValidateHeartbeat(request))
	request.Metrics.CpuPercent = 100
	request.Metrics.MemoryUsedBytes = 101
	require.Error(t, ValidateHeartbeat(request))
	request.Metrics.MemoryUsedBytes = 50
	request.Metrics.Connections = math.MaxUint64
	require.Error(t, ValidateHeartbeat(request))
	require.True(t, Online(100, int64(OfflineAfter)+100))
	require.False(t, Online(100, int64(OfflineAfter)+101))
	require.False(t, Online(0, 0))
	require.False(t, Online(100, 99))
	result := &pb.TaskResultRequest{Id: 1, LeaseRevision: 2, ErrorCode: "UNSUPPORTED_TASK"}
	require.NoError(t, ValidateResult(result))
	result.Success = true
	require.Error(t, ValidateResult(result))
	result.ErrorCode = ""
	require.NoError(t, ValidateResult(result))
	result.LeaseRevision = 0
	require.Error(t, ValidateResult(result))
}
