package biz

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"context"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

type AgentRuntimeRepository interface {
	Credential(context.Context, uint64) ([]byte, error)
	HeartbeatAgent(context.Context, uint64, *pb.HeartbeatRequest) error
	DesiredVersion(context.Context, uint64) (uint64, error)
	HasNodeTasks(context.Context, uint64) (bool, error)
}
type AgentHeartbeat struct {
	Repository AgentRuntimeRepository
	Now        func() time.Time
}

func (u *AgentHeartbeat) Heartbeat(ctx context.Context, nodeID uint64, req *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	if err := agentproto.ValidateHeartbeat(req); err != nil {
		return nil, AgentError("INVALID_REQUEST")
	}
	if err := u.Repository.HeartbeatAgent(ctx, nodeID, req); err != nil {
		return nil, err
	}
	version, err := u.Repository.DesiredVersion(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	tasks, err := u.Repository.HasNodeTasks(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	return &pb.HeartbeatResponse{DesiredVersion: version, HasTasks: tasks, ServerTime: timestamppb.New(u.Now().UTC())}, nil
}
