package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/agentproto"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestM509AuthenticatedPackageActivity_U082(t *testing.T) {
	redisServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: redisServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	fixture := newMachineFixture(t, enttest.NewEntClientForTest(t), "sqlite3", cache)
	h, _, err := communicationRoutes(fixture.service, false)
	require.NoError(t, err)
	raw, err := agentproto.Encode(fixture.request)
	require.NoError(t, err)
	registered := machineRequest(t, h, fixture, http.MethodPost, "/agent/v1/register", raw, 0)
	require.Equal(t, http.StatusOK, registered.Code)
	var identity agentpb.RegisterResponse
	require.NoError(t, agentproto.Decode(registered.Body.Bytes(), &identity))

	var calls int
	agents := fixture.service.Runtime.(*data.NodeAgentRepo)
	agents.StorePackageActivity = func(_ context.Context, _ *ent.Tx, id, version uint64, now time.Time, got *agentpb.PackageActivity) error {
		calls++
		require.Equal(t, identity.NodeId, id)
		require.EqualValues(t, 4, version)
		require.False(t, now.IsZero())
		require.Len(t, got.Connections, 1)
		require.NotNil(t, got.Connections[0].Connections)
		require.Zero(t, got.Connections[0].GetConnections())
		return nil
	}
	req := &agentpb.HeartbeatRequest{
		AppliedVersion: 4, SupportedSchemaVersions: []uint32{1},
		AgentVersion: "TEST ONLY", OpenrestyVersion: "1.27.1.2", Metrics: &agentpb.Metrics{},
		PackageActivity: &agentpb.PackageActivity{
			ConfigVersion: 4, ConfigSha256: strings.Repeat("a", 64), SampledAt: timestamppb.Now(),
			Connections: []*agentpb.PackageConnectionSample{{UserPackageId: 9, Connections: proto.Uint64(0)}},
		},
	}
	const heartbeat = "/agent/v1/heartbeat"
	raw, err = agentproto.Encode(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, machineRequest(t, h, fixture, http.MethodPost, heartbeat, raw, 0).Code)
	require.Zero(t, calls)
	require.Equal(t, http.StatusOK, machineRequest(t, h, fixture, http.MethodPost, heartbeat, raw, identity.NodeId).Code)
	require.Equal(t, 1, calls)
	req.PackageActivity.Connections[0].Connections = nil
	raw, err = agentproto.Encode(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, machineRequest(t, h, fixture, http.MethodPost, heartbeat, raw, identity.NodeId).Code)
	req.PackageActivity = nil
	raw, err = agentproto.Encode(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, machineRequest(t, h, fixture, http.MethodPost, heartbeat, raw, identity.NodeId).Code)
	require.Equal(t, 1, calls)
}
