package routepolicy

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

// HTTPRoutes 枚举真实 mux 中的处理器，包括 Kratos WalkRoute 会跳过的无方法处理器。 / Inspect every actual mux handler, including methodless registrations.
// 必须在开始服务前完成所有注册及校验，不支持并发动态增加路由。
type HTTPRoutes struct {
	router *mux.Router
	err    error
}

func NewHTTPRoutes() *HTTPRoutes {
	return &HTTPRoutes{}
}

// Capture 作为 Kratos 最后一个 http.Filter 传入，直接接收最内层的实际 mux。 / Capture the actual mux as the innermost Kratos filter.
// 其余 CORS 等过滤器仍正常包裹该 mux，不改变请求处理行为。
func (r *HTTPRoutes) Capture(next http.Handler) http.Handler {
	if r.router != nil || r.err != nil {
		r.err = fmt.Errorf("HTTP route inventory was captured more than once")
		return next
	}
	router, ok := next.(*mux.Router)
	if !ok {
		r.err = fmt.Errorf("HTTP route inventory requires the actual mux router, received %T", next)
		return next
	}
	r.router = router
	return next
}

// Endpoints 拒绝未声明方法、没有路径或使用宽泛前缀的处理器，不能静默跳过。 / Reject handlers without explicit methods and exact path templates.
func (r *HTTPRoutes) Endpoints() ([]Endpoint, error) {
	if r == nil {
		return nil, fmt.Errorf("HTTP route inventory is nil")
	}
	if r.err != nil {
		return nil, r.err
	}
	if r.router == nil {
		return nil, fmt.Errorf("HTTP route inventory was not captured")
	}
	var endpoints []Endpoint
	err := r.router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		if err := route.GetError(); err != nil {
			return fmt.Errorf("invalid actual route: %w", err)
		}
		if route.GetHandler() == nil {
			// 仅有 matcher 的子路由容器不处理请求；Walk 仍会遍历其子路由。 / Skip matcher-only containers while walking their children.
			return nil
		}
		path, err := route.GetPathTemplate()
		if err != nil {
			return fmt.Errorf("actual HTTP handler has no path template: %w", err)
		}
		methods, err := route.GetMethods()
		if err != nil || len(methods) == 0 {
			return fmt.Errorf("actual HTTP handler %q has no explicit method", path)
		}
		pathRegexp, err := route.GetPathRegexp()
		if err != nil {
			return fmt.Errorf("actual HTTP handler %q has invalid path: %w", path, err)
		}
		if !hasEndAnchor(pathRegexp) {
			return fmt.Errorf("actual HTTP handler %q is a prefix route without an exact template", path)
		}
		for _, method := range methods {
			endpoint := Endpoint{Method: method, Path: path}
			if err := validateEndpoint(endpoint); err != nil {
				return err
			}
			endpoints = append(endpoints, endpoint)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return endpoints, nil
}

func hasEndAnchor(expression string) bool {
	if !strings.HasSuffix(expression, "$") {
		return false
	}
	// 路径字面量末尾的 \$ 不是 mux 精确路由追加的结束锚点。 / An escaped literal dollar is not an end anchor.
	backslashes := 0
	for i := len(expression) - 2; i >= 0 && expression[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 0
}
