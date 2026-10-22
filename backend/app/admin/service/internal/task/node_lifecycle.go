package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
)

type NodeLifecycleExecutor interface {
	Execute(context.Context, *biz.TaskJob) error
}

func RegisterNodeLifecycle(registry *Registry, repo NodeLifecycleExecutor) error {
	return registry.Register(biz.NodeLifecycleTask, repo.Execute)
}
