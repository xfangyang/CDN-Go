package biz

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/usageproto"
	"context"
	"time"
)

const TelemetryTask = "ES_PROJECT"

// TelemetryTaskPriority sorts statistics projection behind every other task kind (default priority is 0).
const TelemetryTaskPriority int32 = -10

type UsageRepository interface {
	StoreUsage(context.Context, uint64, []usageproto.Row) error
}
type Usage struct {
	Repository UsageRepository
	Now        func() time.Time
}

func (u *Usage) Report(ctx context.Context, nodeID uint64, req *pb.UsageRequest) (*pb.UsageResponse, error) {
	if u == nil || u.Repository == nil || u.Now == nil {
		return nil, AgentError("UNAVAILABLE")
	}
	rows, e := usageproto.Validate(req, u.Now().UTC())
	if e != nil || !ValidNodeID(nodeID) {
		return nil, AgentError("INVALID_REQUEST")
	}
	digest, e := usageproto.Digest(req)
	if e != nil {
		return nil, AgentError("INVALID_REQUEST")
	}
	if e = u.Repository.StoreUsage(ctx, nodeID, rows); e != nil {
		return nil, e
	}
	return &pb.UsageResponse{Sha256: digest}, nil
}
