package biz

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"context"
	"errors"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

type NodeTaskRepository interface {
	ClaimNodeTask(context.Context, uint64) (*pb.NodeTask, error)
	CompleteNodeTask(context.Context, uint64, *pb.TaskResultRequest) error
	DesiredVersion(context.Context, uint64) (uint64, error)
}
type AgentWakeup interface {
	Watch(context.Context, uint64) (<-chan struct{}, func() error, error)
	Notify(context.Context, uint64) error
}
type NodeTasks struct {
	Repository NodeTaskRepository
	Wakeup     AgentWakeup
	Now        func() time.Time
	Recheck    time.Duration
}

func (u *NodeTasks) Poll(ctx context.Context, id uint64, req *pb.PollTasksRequest) (response *pb.PollTasksResponse, err error) {
	if req == nil || req.Wait > uint32(agentproto.PollWait/time.Second) || req.KnownVersion > uint64(^uint64(0)>>1) {
		return nil, AgentError("INVALID_REQUEST")
	}
	var wake <-chan struct{}
	closeWatch := func() error { return nil }
	if u.Wakeup != nil {
		wake, closeWatch, err = u.Wakeup.Watch(ctx, id)
		if err != nil {
			return nil, AgentError("UNAVAILABLE")
		}
	}
	defer func() { err = errors.Join(err, closeWatch()) }()
	timeout := time.NewTimer(time.Duration(req.Wait) * time.Second)
	defer timeout.Stop()
	recheck := u.Recheck
	if recheck <= 0 {
		recheck = time.Second
	}
	tick := time.NewTicker(recheck)
	defer tick.Stop()
	snapshot := func() (*pb.PollTasksResponse, error) {
		task, err := u.Repository.ClaimNodeTask(ctx, id)
		if err != nil {
			return nil, err
		}
		version, err := u.Repository.DesiredVersion(ctx, id)
		if err != nil {
			return nil, err
		}
		result := &pb.PollTasksResponse{Tasks: []*pb.NodeTask{}, DesiredVersion: version, ServerTime: timestamppb.New(u.Now().UTC())}
		if task != nil {
			result.Tasks = append(result.Tasks, task)
		}
		return result, nil
	}
	initial, err := snapshot()
	if err != nil {
		return nil, err
	}
	if len(initial.Tasks) > 0 || initial.DesiredVersion != req.KnownVersion || req.Wait == 0 {
		return initial, nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			return snapshot()
		case <-wake:
		case <-tick.C:
		}
		result, err := snapshot()
		if err != nil {
			return nil, err
		}
		if len(result.Tasks) > 0 || result.DesiredVersion != initial.DesiredVersion {
			return result, nil
		}
	}
}
func (u *NodeTasks) Result(ctx context.Context, id uint64, req *pb.TaskResultRequest) error {
	if agentproto.ValidateResult(req) != nil {
		return AgentError("INVALID_REQUEST")
	}
	return u.Repository.CompleteNodeTask(ctx, id, req)
}
