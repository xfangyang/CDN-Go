package service

import (
	"context"
	"testing"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"

	"github.com/stretchr/testify/require"
)

type fakeBans struct {
	node   uint64
	events []*pb.BanEvent
}

func (f *fakeBans) Ingest(_ context.Context, node uint64, events []*pb.BanEvent) (uint32, error) {
	f.node, f.events = node, events
	return uint32(len(events)), nil
}

func TestM707AgentEventsAreRecordedForTheCallingNodeOnly(t *testing.T) { // §9.12 封禁事件上报
	bans := &fakeBans{}
	s := &AgentService{Bans: bans}
	node := context.WithValue(context.Background(), agentIdentityKey{}, uint64(9))
	response, err := s.Events(node, &pb.EventsRequest{Bans: []*pb.BanEvent{{Ip: "203.0.113.9", Seconds: 60}}})
	require.NoError(t, err)
	require.Equal(t, uint32(1), response.Accepted)
	require.Equal(t, uint64(9), bans.node, "the node is the one that signed the request, never a field of the report")

	_, err = s.Events(context.Background(), &pb.EventsRequest{})
	require.Error(t, err, "an unauthenticated caller reports nothing")
	_, err = s.Events(node, &pb.EventsRequest{Bans: make([]*pb.BanEvent, biz.MaxBanEvents+1)})
	require.Error(t, err, "a report is bounded")
	_, err = (&AgentService{}).Events(node, &pb.EventsRequest{})
	require.Error(t, err)
}
