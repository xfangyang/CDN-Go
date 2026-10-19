package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"fmt"
	"slices"
)

type Executor func(context.Context, *biz.TaskJob) error
type Registry struct{ handlers map[string]Executor }

func NewRegistry() *Registry { return &Registry{handlers: map[string]Executor{}} }
func (r *Registry) Register(kind string, execute Executor) error {
	if !slices.Contains(biz.TaskTypes, kind) || execute == nil || r.handlers[kind] != nil {
		return fmt.Errorf("invalid or duplicate task registration: %s", kind)
	}
	r.handlers[kind] = execute
	return nil
}
func (r *Registry) Execute(ctx context.Context, job *biz.TaskJob) error {
	execute := r.handlers[job.Kind]
	if execute == nil {
		return biz.CustomerError("TASK_TYPE_UNREGISTERED")
	}
	return execute(ctx, job)
}
