package agentproto

import (
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestM509HeartbeatPackageActivity_U082(t *testing.T) {
	minute := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	req := &pb.HeartbeatRequest{
		AppliedVersion: 4, SupportedSchemaVersions: []uint32{1},
		AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", Metrics: &pb.Metrics{},
	}
	require.NoError(t, ValidateHeartbeat(req))
	req.PackageActivity = &pb.PackageActivity{
		ConfigVersion: 4, ConfigSha256: strings.Repeat("a", 64),
		SampledAt:   timestamppb.New(minute.Add(135 * time.Second)),
		Connections: []*pb.PackageConnectionSample{{UserPackageId: 9, Connections: proto.Uint64(0)}},
		TrafficMinutes: []*pb.PackageTrafficMinute{
			{UserPackageId: 9, Minute: timestamppb.New(minute), BytesOut: proto.Uint64(0)},
			{UserPackageId: 9, Minute: timestamppb.New(minute.Add(time.Minute)), BytesOut: proto.Uint64(3)},
		},
	}
	raw, err := Encode(req)
	require.NoError(t, err)
	var decoded pb.HeartbeatRequest
	require.NoError(t, Decode(raw, &decoded))
	require.NoError(t, ValidateHeartbeat(&decoded))
	require.True(t, proto.Equal(req, &decoded))

	for name, change := range map[string]func(*pb.PackageActivity){
		"version":               func(a *pb.PackageActivity) { a.ConfigVersion++ },
		"digest":                func(a *pb.PackageActivity) { a.ConfigSha256 = strings.Repeat("G", 64) },
		"connection timestamp":  func(a *pb.PackageActivity) { a.SampledAt = nil },
		"missing package":       func(a *pb.PackageActivity) { a.Connections[0].UserPackageId = 0 },
		"missing count":         func(a *pb.PackageActivity) { a.Connections[0].Connections = nil },
		"missing bytes":         func(a *pb.PackageActivity) { a.TrafficMinutes[0].BytesOut = nil },
		"duplicate connections": func(a *pb.PackageActivity) { a.Connections = append(a.Connections, a.Connections[0]) },
		"minute alignment":      func(a *pb.PackageActivity) { a.TrafficMinutes[0].Minute.Seconds++ },
		"duplicate minute":      func(a *pb.PackageActivity) { a.TrafficMinutes = append(a.TrafficMinutes, a.TrafficMinutes[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			input := proto.CloneOf(req)
			change(input.PackageActivity)
			require.ErrorIs(t, ValidateHeartbeat(input), ErrInvalid)
		})
	}
	req.PackageActivity.Connections = nil
	req.PackageActivity.SampledAt = nil
	require.NoError(t, ValidateHeartbeat(req))
}
