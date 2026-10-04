package authorizer

import (
	"context"
	"sync"

	"github.com/go-kratos/kratos/v2/errors"

	authzEngine "github.com/tx7do/kratos-authz/engine"
)

// ErrUnavailable 在策略未就绪时返回稳定的 503 错误。 / ErrUnavailable reports a stable 503 until policies are ready.
var ErrUnavailable = errors.New(503, "AUTHZ_UNAVAILABLE", "权限服务暂时不可用")

var errDenyAllEngine = ErrUnavailable

// denyAllEngine 拒绝所有判定与策略写入。 / denyAllEngine rejects all decisions and policy writes.
type denyAllEngine struct{}

func (denyAllEngine) Name() string { return "deny-all" }

func (denyAllEngine) IsAuthorized(
	_ context.Context,
	_ authzEngine.Subject,
	_ authzEngine.Action,
	_ authzEngine.Resource,
	_ authzEngine.Project,
) (bool, error) {
	return false, errDenyAllEngine
}

func (denyAllEngine) ProjectsAuthorized(
	_ context.Context,
	_ authzEngine.Subjects,
	_ authzEngine.Action,
	_ authzEngine.Resource,
	_ authzEngine.Projects,
) (authzEngine.Projects, error) {
	return nil, errDenyAllEngine
}

func (denyAllEngine) FilterAuthorizedPairs(
	_ context.Context,
	_ authzEngine.Subjects,
	_ authzEngine.Pairs,
) (authzEngine.Pairs, error) {
	return nil, errDenyAllEngine
}

func (denyAllEngine) FilterAuthorizedProjects(
	_ context.Context,
	_ authzEngine.Subjects,
) (authzEngine.Projects, error) {
	return nil, errDenyAllEngine
}

func (denyAllEngine) SetPolicies(
	_ context.Context,
	_ authzEngine.PolicyMap,
	_ authzEngine.RoleMap,
) error {
	return errDenyAllEngine
}

// policyEngine 保持稳定引用并同步策略替换与判定。 / policyEngine keeps a stable reference and serializes replacement with decisions.
// 只由 ResetPolicies 发布完整引擎。 / Only ResetPolicies publishes complete engines.
type policyEngine struct {
	mu      sync.RWMutex
	current authzEngine.Engine
}

func (e *policyEngine) replace(current authzEngine.Engine) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = current
}

func (e *policyEngine) Name() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.current.Name()
}

func (e *policyEngine) IsAuthorized(ctx context.Context, subject authzEngine.Subject, action authzEngine.Action, resource authzEngine.Resource, project authzEngine.Project) (bool, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.current.IsAuthorized(ctx, subject, action, resource, project)
}

func (e *policyEngine) ProjectsAuthorized(ctx context.Context, subjects authzEngine.Subjects, action authzEngine.Action, resource authzEngine.Resource, projects authzEngine.Projects) (authzEngine.Projects, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.current.ProjectsAuthorized(ctx, subjects, action, resource, projects)
}

func (e *policyEngine) FilterAuthorizedPairs(ctx context.Context, subjects authzEngine.Subjects, pairs authzEngine.Pairs) (authzEngine.Pairs, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.current.FilterAuthorizedPairs(ctx, subjects, pairs)
}

func (e *policyEngine) FilterAuthorizedProjects(ctx context.Context, subjects authzEngine.Subjects) (authzEngine.Projects, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.current.FilterAuthorizedProjects(ctx, subjects)
}

// SetPolicies 禁止绕过完整加载与原子发布。 / SetPolicies prevents bypassing complete loading and atomic publication.
func (e *policyEngine) SetPolicies(context.Context, authzEngine.PolicyMap, authzEngine.RoleMap) error {
	return errDenyAllEngine
}
