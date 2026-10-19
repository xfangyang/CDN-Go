// Package routepolicy 保存显式路由权限声明。实际注册的路由不能反向生成授权策略。 / Store explicit policies independently of registered routes.
package routepolicy

import (
	"cdn-go/pkg/constants"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Portal 是路由所属的门户，不代表是否免除认证。 / Identify the portal independently of authentication exemptions.
type Portal string

const (
	PortalAdmin  Portal = "admin"
	PortalUser   Portal = "user"
	PortalOpen   Portal = "open"
	PortalAgent  Portal = "agent"
	PortalPublic Portal = "public"
)

// Endpoint 唯一标识一个 HTTP 方法及其路由模板。 / Identify an HTTP method and route template.
type Endpoint struct {
	Method string
	Path   string
}

// Route 显式声明权限或公开属性。公开入口仍可自行校验签名或操作票据。 / Declare permission or public access without bypassing endpoint-specific checks.
type Route struct {
	Method     string
	Path       string
	Operation  string
	Permission string
	Public     bool
	Portal     Portal
	License    LicenseAction
}

// LicenseAction is explicit business intent, independent of method and authentication. / R-LIC-05：显式动作类别。
type LicenseAction string

const (
	LicenseRead        LicenseAction = "read"
	LicenseBusiness    LicenseAction = "business_write"
	LicenseSecurity    LicenseAction = "security_recovery"
	LicenseRecovery    LicenseAction = "license_recovery"
	LicenseIngest      LicenseAction = "ingest"
	LicenseMaintenance LicenseAction = "maintenance"
)

// Registry 是构造后只读的权限登记表。 / Keep validated route policies immutable.
type Registry struct {
	routes []Route
	byKey  map[Endpoint]Route
}

// New 校验静态声明；任何错误都不返回可用的登记表。 / Reject invalid declarations before exposing a registry.
func New(routes []Route) (*Registry, error) {
	registry := &Registry{routes: slices.Clone(routes), byKey: make(map[Endpoint]Route, len(routes))}
	var problems []error
	for _, route := range routes {
		switch route.License {
		case LicenseRead, LicenseBusiness, LicenseSecurity, LicenseRecovery, LicenseIngest, LicenseMaintenance:
		default:
			problems = append(problems, fmt.Errorf("route %s %s requires an explicit license action", route.Method, route.Path))
		}
		key := Endpoint{Method: route.Method, Path: route.Path}
		if err := validateEndpoint(key); err != nil {
			problems = append(problems, err)
		}
		switch route.Portal {
		case PortalAdmin, PortalUser, PortalOpen, PortalAgent, PortalPublic:
		default:
			problems = append(problems, fmt.Errorf("route %s %s has invalid portal %q", route.Method, route.Path, route.Portal))
		}
		if route.Public {
			if route.Permission != "" {
				problems = append(problems, fmt.Errorf("public route %s %s also declares a permission", route.Method, route.Path))
			}
		} else if strings.TrimSpace(route.Operation) == "" || strings.TrimSpace(route.Permission) == "" {
			problems = append(problems, fmt.Errorf("protected route %s %s requires operation and permission", route.Method, route.Path))
		}
		if _, exists := registry.byKey[key]; exists {
			problems = append(problems, fmt.Errorf("duplicate route declaration: %s %s", route.Method, route.Path))
		}
		registry.byKey[key] = route
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	return registry, nil
}

// Lookup 只匹配声明的精确方法和模板；不猜测前缀、权限或公开属性。 / Match only explicitly declared methods and templates.
func (r *Registry) Lookup(method, path string) (Route, bool) {
	if r == nil {
		return Route{}, false
	}
	route, ok := r.byKey[Endpoint{Method: method, Path: path}]
	return route, ok
}

// Routes 返回副本，调用者不能修改登记表。 / Return a copy to preserve registry immutability.
func (r *Registry) Routes() []Route {
	if r == nil {
		return nil
	}
	return slices.Clone(r.routes)
}

// ValidateRoutes 双向比较真实路由与声明，拒绝遗漏、陈旧声明和真实重复注册。 / Reject missing, stale or duplicate registrations in both directions.
func (r *Registry) ValidateRoutes(actual []Endpoint) error {
	if r == nil {
		return fmt.Errorf("route registry is nil")
	}
	seen := make(map[Endpoint]bool, len(actual))
	var problems []error
	for _, endpoint := range actual {
		if err := validateEndpoint(endpoint); err != nil {
			problems = append(problems, err)
		}
		if seen[endpoint] {
			problems = append(problems, fmt.Errorf("duplicate actual route: %s %s", endpoint.Method, endpoint.Path))
		}
		seen[endpoint] = true
		if _, ok := r.byKey[endpoint]; !ok {
			problems = append(problems, fmt.Errorf("undeclared actual route: %s %s", endpoint.Method, endpoint.Path))
		}
	}
	for _, route := range r.routes {
		if !seen[Endpoint{Method: route.Method, Path: route.Path}] {
			problems = append(problems, fmt.Errorf("declared route is not registered: %s %s", route.Method, route.Path))
		}
	}
	return errors.Join(problems...)
}

func validateEndpoint(endpoint Endpoint) error {
	switch endpoint.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
	default:
		return fmt.Errorf("route %q has invalid method %q", endpoint.Path, endpoint.Method)
	}
	if !strings.HasPrefix(endpoint.Path, "/") || strings.TrimSpace(endpoint.Path) != endpoint.Path || strings.ContainsAny(endpoint.Path, "?#\r\n") {
		return fmt.Errorf("route %s has invalid path %q", endpoint.Method, endpoint.Path)
	}
	return nil
}

// PermissionCodes 是接口绑定的唯一来源，保留平台管理员的完整管理权限。 / Sole source for API bindings, including the existing platform administrator grant.
func (r Route) PermissionCodes() []string {
	if r.Public {
		return nil
	}
	if r.Permission == constants.SystemPlatformAdminPermissionCode {
		return []string{r.Permission}
	}
	return []string{r.Permission, constants.SystemPlatformAdminPermissionCode}
}
