package tasks

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"errors"
)

// Execute has no M6/M7/upgrade executors in M3-02; every unsupported action fails explicitly. / 不伪造成功。
func Execute(task *pb.NodeTask) *pb.TaskResultRequest {
	return &pb.TaskResultRequest{Id: task.Id, LeaseRevision: task.LeaseRevision, Success: false, ErrorCode: "UNSUPPORTED_TASK"}
}

// Flush retries a durable result after a lost response; stale leases are discarded without running another effect. / 主控 CAS 决定结果归属。
func Flush(ctx context.Context, store *state.Store, c *client.Client) error {
	pending, err := store.PendingResult()
	if err != nil || pending == nil {
		return err
	}
	if err = c.Result(ctx, pending); err != nil {
		var failure *client.Failure
		if !errors.As(err, &failure) || failure.Status != 409 {
			return err
		}
	}
	if clearErr := store.ClearResult(); clearErr != nil {
		return errors.Join(err, clearErr)
	}
	return err
}
func Handle(ctx context.Context, store *state.Store, c *client.Client, task *pb.NodeTask) error {
	if err := store.SaveResult(Execute(task)); err != nil {
		return err
	}
	return Flush(ctx, store, c)
}
