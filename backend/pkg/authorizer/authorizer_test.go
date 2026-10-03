package authorizer

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	"github.com/tx7do/kratos-authz/engine/casbin"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
)

type stubProvider struct {
	policyData PermissionDataMap
	provideErr error
	provide    func(context.Context) (PermissionDataMap, error)
}

func (*stubProvider) ProvideModels(string) ModelDataMap { return nil }
func (p *stubProvider) ProvidePolicies(ctx context.Context) (PermissionDataMap, error) {
	if p.provide != nil {
		return p.provide(ctx)
	}
	return p.policyData, p.provideErr
}
func authorizerContext(cfg *conf.Bootstrap) *bootstrap.Context {
	return bootstrap.NewContextWithParam(context.Background(), nil, cfg, bLogger.NopLogger())
}
func casbinContext() *bootstrap.Context {
	return authorizerContext(&conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}})
}
func samplePermData() PermissionDataMap {
	return PermissionDataMap{
		"platform:admin":  {{Path: "/api/admin/v1/users", Method: "GET", Domain: "0"}},
		"platform:viewer": {{Path: "/api/admin/v1/users/{id}", Method: "GET", Domain: "0"}},
	}
}

// R-AUTH-06：缺少配置或引擎不受支持时启动失败。 / Missing configuration or unsupported engines stop startup.
func TestNewAuthorizer_R_AUTH_06_RequiresCasbin(t *testing.T) {
	cases := map[string]*bootstrap.Context{
		"nil context":       nil,
		"nil config":        authorizerContext(nil),
		"nil authorization": authorizerContext(&conf.Bootstrap{}),
	}
	for _, kind := range []string{"", "noop", "opa", "zanzibar", "unknown"} {
		cases["engine="+kind] = authorizerContext(&conf.Bootstrap{Authz: &conf.Authorization{Type: kind}})
	}
	for name, ctx := range cases {
		t.Run(name, func(t *testing.T) {
			a, err := NewAuthorizer(ctx, &stubProvider{})
			require.Error(t, err)
			assert.Nil(t, a)
		})
	}
	a, err := NewAuthorizer(casbinContext(), nil)
	require.Error(t, err)
	assert.Nil(t, a)
}

// R-AUTH-06：初始化错误可见，不返回兜底引擎。 / Initialization errors are visible without returning a fallback engine.
func TestNewAuthorizer_R_AUTH_06_PropagatesEngineFailure(t *testing.T) {
	boom := errors.New("injected casbin initialization failure")
	a, err := newAuthorizer(casbinContext(), &stubProvider{}, func(context.Context) (authzEngine.Engine, error) {
		return nil, boom
	})
	require.ErrorIs(t, err, boom)
	assert.Nil(t, a)
	for _, engine := range []authzEngine.Engine{nil, denyAllEngine{}} {
		a, err = newAuthorizer(casbinContext(), &stubProvider{}, func(context.Context) (authzEngine.Engine, error) {
			return engine, nil
		})
		require.Error(t, err)
		assert.Nil(t, a)
	}
}

// R-AUTH-06：真实 Casbin 只允许匹配策略的路由。 / Real Casbin grants only routes with matching policies.
func TestAuthorizer_R_AUTH_06_DefaultDenyAndExplicitGrant(t *testing.T) {
	provider := &stubProvider{policyData: samplePermData()}
	a, err := NewAuthorizer(casbinContext(), provider)
	require.NoError(t, err)
	cached := a.Engine()
	ctx := context.Background()
	allowed, err := cached.IsAuthorized(ctx, "platform:admin", "GET", "/api/admin/v1/users", "0")
	require.NoError(t, err)
	require.False(t, allowed)
	require.NoError(t, a.ResetPolicies(ctx))
	require.Same(t, cached, a.Engine(), "middleware must retain the live policy gate")
	for _, tc := range []struct {
		subject, action, path, domain string
		allowed                       bool
	}{
		{"platform:admin", "GET", "/api/admin/v1/users", "0", true},
		{"platform:viewer", "GET", "/api/admin/v1/users/42", "0", false},
		{"platform:viewer", "GET", "/api/admin/v1/users/{id}", "0", true},
		{"platform:viewer", "GET", "/api/admin/v1/users/walk-route", "0", false},
		{"platform:viewer", "GET", "/api/admin/v1/users/42/roles", "0", false},
		{"platform:viewer", "GET", "/api/admin/v1/users/", "0", false},
		{"platform:viewer", "GET", "/api/admin/v1/users", "0", false},
		{"", "GET", "/api/admin/v1/users", "0", false},
		{"unbound-role", "GET", "/api/admin/v1/users", "0", false},
		{"platform:admin", "DELETE", "/api/admin/v1/users", "0", false},
		{"platform:admin", "GET", "/api/admin/v1/unregistered", "0", false},
		{"platform:admin", "GET", "/api/admin/v1/users", "9", false},
	} {
		allowed, err = cached.IsAuthorized(ctx, authzEngine.Subject(tc.subject), authzEngine.Action(tc.action), authzEngine.Resource(tc.path), authzEngine.Project(tc.domain))
		require.NoError(t, err)
		assert.Equal(t, tc.allowed, allowed, "%+v", tc)
	}
	provider.policyData = nil
	require.NoError(t, a.ResetPolicies(ctx))
	allowed, err = cached.IsAuthorized(ctx, "platform:admin", "GET", "/api/admin/v1/users", "0")
	require.NoError(t, err)
	assert.False(t, allowed, "an empty successful snapshot must revoke old grants")
}

type failingPolicyEngine struct {
	denyAllEngine
	err error
}

func (*failingPolicyEngine) Name() string { return "casbin" }
func (e *failingPolicyEngine) SetPolicies(context.Context, authzEngine.PolicyMap, authzEngine.RoleMap) error {
	return e.err
}

func assertAllDenied(t *testing.T, engine authzEngine.Engine) {
	t.Helper()
	ctx := context.Background()
	allowed, err := engine.IsAuthorized(ctx, "platform:admin", "GET", "/api/admin/v1/users", "0")
	assert.False(t, allowed)
	assert.ErrorIs(t, err, errDenyAllEngine)
	projects, err := engine.ProjectsAuthorized(ctx, nil, "GET", "/api/admin/v1/users", nil)
	assert.Empty(t, projects)
	assert.ErrorIs(t, err, errDenyAllEngine)
	pairs, err := engine.FilterAuthorizedPairs(ctx, nil, nil)
	assert.Empty(t, pairs)
	assert.ErrorIs(t, err, errDenyAllEngine)
	projects, err = engine.FilterAuthorizedProjects(ctx, nil)
	assert.Empty(t, projects)
	assert.ErrorIs(t, err, errDenyAllEngine)
	assert.Error(t, engine.SetPolicies(ctx, nil, nil))
}

// R-AUTH-06：取数、初始化或加载失败撤销旧授权。 / Provider, initialization and loading failures revoke cached grants.
func TestResetPolicies_R_AUTH_06_FailuresRemainDenied(t *testing.T) {
	for _, stage := range []string{"provider", "initialization", "invalid engine", "loading", "cancellation"} {
		t.Run(stage, func(t *testing.T) {
			boom := errors.New("injected policy failure")
			provider := &stubProvider{policyData: samplePermData()}
			a, err := NewAuthorizer(casbinContext(), provider)
			require.NoError(t, err)
			require.NoError(t, a.ResetPolicies(context.Background()))
			cached := a.Engine()
			allowed, err := cached.IsAuthorized(context.Background(), "platform:admin", "GET", "/api/admin/v1/users", "0")
			require.NoError(t, err)
			require.True(t, allowed)
			ctx := context.Background()
			switch stage {
			case "provider":
				provider.provideErr = boom
			case "initialization":
				a.newEngine = func(context.Context) (authzEngine.Engine, error) { return nil, boom }
			case "invalid engine":
				a.newEngine = func(context.Context) (authzEngine.Engine, error) { return nil, nil }
			case "loading":
				a.newEngine = func(context.Context) (authzEngine.Engine, error) { return &failingPolicyEngine{err: boom}, nil }
			case "cancellation":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				boom = context.Canceled
			}
			err = a.ResetPolicies(ctx)
			require.Error(t, err)
			if stage != "invalid engine" {
				require.ErrorIs(t, err, boom)
			}
			assertAllDenied(t, cached)
		})
	}
}

// R-AUTH-06：重载期间拒绝访问，成功后恢复。 / Reloading denies access until the new snapshot succeeds.
func TestResetPolicies_R_AUTH_06_DeniesDuringReloadAndRecovers(t *testing.T) {
	provider := &stubProvider{policyData: samplePermData()}
	a, err := NewAuthorizer(casbinContext(), provider)
	require.NoError(t, err)
	require.NoError(t, a.ResetPolicies(context.Background()))
	cached := a.Engine()
	provider.provideErr = errors.New("transient failure")
	require.Error(t, a.ResetPolicies(context.Background()))
	assertAllDenied(t, cached)
	entered, release := make(chan struct{}), make(chan struct{})
	provider.provide = func(context.Context) (PermissionDataMap, error) {
		close(entered)
		<-release
		return samplePermData(), nil
	}
	done := make(chan error, 1)
	go func() { done <- a.ResetPolicies(context.Background()) }()
	<-entered
	assertAllDenied(t, cached)
	close(release)
	require.NoError(t, <-done)
	allowed, err := cached.IsAuthorized(context.Background(), "platform:admin", "GET", "/api/admin/v1/users", "0")
	require.NoError(t, err)
	assert.True(t, allowed)
}

// R-AUTH-06：保留 GoWind 角色编码和租户匹配。 / Policy generation preserves GoWind role codes and tenant matching.
func TestGenerateCasbinPolicies_R_AUTH_06_PreservesGoWindCodes(t *testing.T) {
	a, err := NewAuthorizer(casbinContext(), &stubProvider{})
	require.NoError(t, err)
	policies := a.generateCasbinPolicies(samplePermData())
	assert.ElementsMatch(t, []casbin.PolicyRule{
		{PType: "p", V0: "platform:admin", V1: "/api/admin/v1/users", V2: "GET", V3: "0"},
		{PType: "p", V0: "platform:viewer", V1: "/api/admin/v1/users/{id}", V2: "GET", V3: "0"},
	}, policies["policies"])
	assert.Empty(t, policies["projects"])
}
