package authorizer

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/casbin/casbin/v2/model"

	authzEngine "github.com/tx7do/kratos-authz/engine"
	"github.com/tx7do/kratos-authz/engine/casbin"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
)

// 精确匹配已解析的路由模板，避免参数权限覆盖固定路径。 / Match resolved templates exactly to protect static sibling routes.
// 保留 GoWind 角色、方法和域语义。 / Preserve GoWind role, method and domain semantics.
const casbinModel = `
[request_definition]
r = sub, obj, act, dom
[policy_definition]
p = sub, obj, act, dom
[role_definition]
g = _, _, _
[policy_effect]
e = some(where (p.eft == allow))
[matchers]
m = g(r.sub, p.sub, r.dom) && r.obj == p.obj && (regexMatch(r.act, p.act) || p.act == 'ANY') && (keyMatch(r.dom, p.dom) || p.dom == '*')
`

type engineFactory func(context.Context) (authzEngine.Engine, error)

// Authorizer 仅允许 Casbin，策略加载失败时拒绝访问。 / Authorizer requires Casbin and denies access when loading fails.
type Authorizer struct {
	log           *bLogger.Helper
	engine        *policyEngine
	provider      Provider
	newEngine     engineFactory
	resetMu       sync.Mutex
	lifetime      context.Context
	cancel        context.CancelFunc
	retries       sync.WaitGroup
	retrying      bool
	closed        bool
	failed        bool
	reloadTimeout time.Duration
	retryDelay    time.Duration
}

func NewAuthorizer(ctx *bootstrap.Context, provider Provider) (*Authorizer, error) {
	return newAuthorizer(ctx, provider, func(ctx context.Context) (authzEngine.Engine, error) {
		policyModel, err := model.NewModelFromString(casbinModel)
		if err != nil {
			return nil, fmt.Errorf("parse casbin model: %w", err)
		}
		return casbin.NewEngine(ctx, casbin.WithModel(policyModel))
	})
}

func newAuthorizer(ctx *bootstrap.Context, provider Provider, factory engineFactory) (*Authorizer, error) {
	if ctx == nil {
		return nil, fmt.Errorf("authorization bootstrap context is required")
	}
	if ctx.GetConfig() == nil || ctx.GetConfig().Authz == nil {
		return nil, fmt.Errorf("authorization configuration is required")
	}
	if kind := ctx.GetConfig().Authz.GetType(); kind != "casbin" {
		return nil, fmt.Errorf("authorization engine must be casbin, got %q", kind)
	}
	if provider == nil {
		return nil, fmt.Errorf("authorization policy provider is required")
	}
	if err := ctx.Context().Err(); err != nil {
		return nil, fmt.Errorf("initialize authorization: %w", err)
	}
	engine, err := factory(ctx.Context())
	if err != nil {
		return nil, fmt.Errorf("initialize casbin engine: %w", err)
	}
	if engine == nil || engine.Name() != "casbin" {
		return nil, fmt.Errorf("casbin initialization returned an invalid engine")
	}
	lifetime, cancel := context.WithCancel(context.Background())
	return &Authorizer{
		lifetime: lifetime, cancel: cancel, reloadTimeout: 30 * time.Second, retryDelay: time.Second,
		log:       ctx.NewLoggerHelper("authorizer"),
		engine:    &policyEngine{current: engine},
		provider:  provider,
		newEngine: factory,
	}, nil
}

// Engine 返回稳定代理，刷新失败对已有中间件立即生效。 / Engine returns a stable proxy that exposes reload failures to middleware.
func (a *Authorizer) Engine() authzEngine.Engine { return a.engine }

// Close 停止后台恢复并等待在途重载退出。 / Stop background recovery and wait for in-flight reloads.
func (a *Authorizer) Close() {
	a.cancel()
	a.resetMu.Lock()
	a.closed = true
	a.resetMu.Unlock()
	a.retries.Wait()
}

// ResetPolicies 先构建，再原子发布；失败时拒绝所有访问并自动恢复。 / Build before publishing; fail closed and retry on failure.
func (a *Authorizer) ResetPolicies(ctx context.Context) error {
	a.resetMu.Lock()
	defer a.resetMu.Unlock()
	if a.closed || a.lifetime.Err() != nil {
		return ErrUnavailable
	}
	detached := context.WithoutCancel(ctx)
	err := a.reload(detached)
	if err != nil && !a.retrying {
		a.retrying = true
		a.retries.Add(1)
		go a.retry(detached)
	}
	return err
}

func (a *Authorizer) reload(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, a.reloadTimeout)
	stop := context.AfterFunc(a.lifetime, cancel)
	defer func() { stop(); cancel() }()
	err := a.build(ctx)
	a.failed = err != nil
	if err != nil {
		a.engine.replace(denyAllEngine{})
		a.log.Errorf(ctx, "reload authorization policies failed; denying access and retrying: %v", err)
		return ErrUnavailable.WithCause(err)
	}
	return nil
}

func (a *Authorizer) retry(ctx context.Context) {
	defer a.retries.Done()
	delay := a.retryDelay
	for {
		timer := time.NewTimer(delay)
		select {
		case <-a.lifetime.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		a.resetMu.Lock()
		if a.lifetime.Err() != nil || !a.failed {
			a.retrying = false
			a.resetMu.Unlock()
			return
		}
		err := a.reload(ctx)
		if err == nil {
			a.retrying = false
		}
		a.resetMu.Unlock()
		if err == nil {
			return
		}
		delay = min(delay*2, time.Minute)
	}
}

func (a *Authorizer) build(ctx context.Context) error {
	result, err := a.provider.ProvidePolicies(ctx)
	if err != nil {
		return fmt.Errorf("provide authorization policies: %w", err)
	}
	policies := a.generateCasbinPolicies(result)
	candidate, err := a.newEngine(ctx)
	if err != nil {
		return fmt.Errorf("initialize casbin policy engine: %w", err)
	}
	if candidate == nil || candidate.Name() != "casbin" {
		return fmt.Errorf("casbin policy initialization returned an invalid engine")
	}
	if err = candidate.SetPolicies(ctx, policies, nil); err != nil {
		return fmt.Errorf("load casbin policies: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("reload authorization policies: %w", err)
	}
	a.engine.replace(candidate)
	a.log.Infof(ctx, "reloaded authorization policies for %d roles", len(result))
	return nil
}

// generateCasbinPolicies 保留 GoWind 权限映射。 / generateCasbinPolicies preserves GoWind role, route, method and tenant mappings.
func (a *Authorizer) generateCasbinPolicies(data PermissionDataMap) authzEngine.PolicyMap {
	var rules []casbin.PolicyRule
	for roleCode, apis := range data {
		for _, api := range apis {
			rules = append(rules, casbin.PolicyRule{
				PType: "p", V0: roleCode, V1: api.Path, V2: api.Method, V3: api.Domain,
			})
		}
	}
	return authzEngine.PolicyMap{"policies": rules, "projects": authzEngine.MakeProjects()}
}
