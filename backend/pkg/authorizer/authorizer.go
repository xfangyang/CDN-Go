package authorizer

import (
	"context"
	"fmt"
	"sync"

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
	log       *bLogger.Helper
	engine    *policyEngine
	provider  Provider
	newEngine engineFactory
	resetMu   sync.Mutex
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
	return &Authorizer{
		log:       ctx.NewLoggerHelper("authorizer"),
		engine:    &policyEngine{current: engine},
		provider:  provider,
		newEngine: factory,
	}, nil
}

// Engine 返回稳定代理，刷新失败对已有中间件立即生效。 / Engine returns a stable proxy that exposes reload failures to middleware.
func (a *Authorizer) Engine() authzEngine.Engine { return a.engine }

// ResetPolicies 先拒绝访问，再完整替换策略。 / ResetPolicies denies access before replacing the complete policy snapshot.
func (a *Authorizer) ResetPolicies(ctx context.Context) error {
	a.resetMu.Lock()
	defer a.resetMu.Unlock()

	a.engine.replace(denyAllEngine{})
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("reload authorization policies: %w", err)
	}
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
