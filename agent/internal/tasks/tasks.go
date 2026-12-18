package tasks

import (
	"cdn-go/agent/internal/acmetoken"
	"cdn-go/agent/internal/cachetask"
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/state"
	"cdn-go/agent/internal/unblock"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Execute fails every task type this agent does not deliver. / 不伪造成功。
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
	return (*Executor)(nil).Handle(ctx, store, c, task)
}

// Executor runs the task types this agent delivers. A nil Executor runs none.
type Executor struct {
	// CacheDir returns the applied proxy_cache_path; empty before the first apply.
	CacheDir  func() string
	Preloader cachetask.Preloader
	// ACMEDir holds HTTP-01 challenge responses read by OpenResty.
	ACMEDir string
	// Node and Kernel lift bans early (UNBLOCK_IP, UNBLOCK_SITE); Kernel is nil without kernel sets. / M7-07
	Node   unblock.Node
	Kernel unblock.Kernel
	Now    func() time.Time
}

// Run executes one task. Purge and preload are idempotent, so a task re-run
// after a crash before its result was saved is harmless. / R-CACHE-03
func (x *Executor) Run(ctx context.Context, task *pb.NodeTask) *pb.TaskResultRequest {
	failed := func() *pb.TaskResultRequest {
		return &pb.TaskResultRequest{Id: task.Id, LeaseRevision: task.LeaseRevision, Success: false, ErrorCode: "TASK_EXECUTION_FAILED"}
	}
	switch {
	case x == nil:
	case task.Type == cachetask.PurgeURL || task.Type == cachetask.PurgeDir:
		p, err := cachetask.Decode(task.Payload)
		if err != nil || x.CacheDir == nil {
			return failed()
		}
		removed, err := cachetask.Purge(ctx, x.CacheDir(), task.Type, p.URLs)
		if err != nil {
			return failed()
		}
		raw, _ := json.Marshal(map[string]int{"removed": removed})
		return &pb.TaskResultRequest{Id: task.Id, LeaseRevision: task.LeaseRevision, Success: true, Result: raw}
	case task.Type == cachetask.PreloadURL:
		p, err := cachetask.Decode(task.Payload)
		if err != nil || x.Preloader.Preload(ctx, p.URLs) != nil {
			return failed()
		}
		return &pb.TaskResultRequest{Id: task.Id, LeaseRevision: task.LeaseRevision, Success: true}
	case task.Type == unblock.IP || task.Type == unblock.Site:
		p, err := unblock.Decode(task.Type, task.Payload)
		if err != nil || x.Node == nil || unblock.Apply(ctx, x.Node, x.Kernel, p) != nil {
			return failed()
		}
		return &pb.TaskResultRequest{Id: task.Id, LeaseRevision: task.LeaseRevision, Success: true}
	case task.Type == acmetoken.Type:
		p, err := acmetoken.Decode(task.Payload)
		now := time.Now
		if x.Now != nil {
			now = x.Now
		}
		if err != nil || acmetoken.Apply(x.ACMEDir, p, now()) != nil {
			return failed()
		}
		return &pb.TaskResultRequest{Id: task.Id, LeaseRevision: task.LeaseRevision, Success: true}
	}
	return Execute(task)
}

func (x *Executor) Handle(ctx context.Context, store *state.Store, c *client.Client, task *pb.NodeTask) error {
	if err := store.SaveResult(x.Run(ctx, task)); err != nil {
		return err
	}
	return Flush(ctx, store, c)
}
