package webui

import (
	"fmt"
	"net/http"

	kratoserrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/gorilla/mux"

	"cdn-go/pkg/apicontract"
)

// ExistingPaths 快照已有路由的路径，防止静态回退吞掉 API 的方法错误。 / ExistingPaths snapshots route paths so static fallback cannot hide API method errors.
func ExistingPaths(router *mux.Router) (func(*http.Request) bool, error) {
	var paths []*mux.Route
	err := router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		if route.GetHandler() == nil {
			return nil
		}
		template, err := route.GetPathTemplate()
		if err != nil {
			return fmt.Errorf("read existing route path: %w", err)
		}
		matcher := mux.NewRouter().NewRoute().Path(template)
		if err := matcher.GetError(); err != nil {
			return err
		}
		paths = append(paths, matcher)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func(r *http.Request) bool {
		for _, matcher := range paths {
			if matcher.Match(r, &mux.RouteMatch{}) {
				return true
			}
		}
		return false
	}, nil
}

// PreserveAPIMethodErrors 保留被后续静态匹配器清除的 mux 方法错误。 / Preserve mux method errors cleared by subsequent static matchers.
func PreserveAPIMethodErrors(router *mux.Router, existing func(*http.Request) bool) {
	previous := router.NotFoundHandler
	router.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if existing(r) {
			apicontract.ErrorEncoder(w, r, kratoserrors.New(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不受支持"))
			return
		}
		if previous != nil {
			previous.ServeHTTP(w, r)
			return
		}
		notFound(w, r)
	})
}
