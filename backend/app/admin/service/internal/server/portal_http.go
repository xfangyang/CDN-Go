package server

import (
	"fmt"
	stdhttp "net/http"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/rpc"
	"google.golang.org/protobuf/proto"

	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/routepolicy"
)

// 隔离门户处理器并保留上游传输配置 / createPortalHTTPServer retains transport options and owns the
// actual mux and its inventory. No request may fall back to DefaultServeMux:
// importing net/http/pprof registers global handlers even when pprof is disabled.
func createPortalHTTPServer(cfg *conf.Bootstrap, inventory *routepolicy.HTTPRoutes, ms ...middleware.Middleware) (*http.Server, error) {
	if cfg == nil || cfg.GetServer().GetRest() == nil {
		return nil, fmt.Errorf("REST configuration is required")
	}
	copyConfig := proto.Clone(cfg).(*conf.Bootstrap)
	cors := copyConfig.Server.Rest.Cors
	copyConfig.Server.Rest.Cors = nil
	copyConfig.Server.Rest.EnablePprof = false
	copyConfig.Server.Rest.EnableSwagger = false
	srv, err := rpc.CreateRestServer(copyConfig, ms...)
	if err != nil {
		return nil, err
	}
	http.ErrorEncoder(apicontract.ErrorEncoder)(srv)
	router, ok := srv.Handler.(*mux.Router)
	if !ok {
		return nil, fmt.Errorf("REST transport must expose the actual mux, received %T", srv.Handler)
	}
	closePortalFallback(router)
	// 不预先规范化路径，交由各门户拒绝穿越和跨目录请求。 / Reject traversal in the portal instead of redirecting a cleaned path.
	router.SkipClean(true)
	srv.Handler = inventory.Capture(router)
	if cors != nil {
		options := []handlers.CORSOption{handlers.AllowedHeaders(cors.Headers), handlers.AllowedMethods(cors.Methods), handlers.AllowedOrigins(cors.Origins)}
		if cors.GetAllowCredentials() {
			options = append(options, handlers.AllowCredentials())
		}
		srv.Handler = handlers.CORS(options...)(srv.Handler)
	}
	srv.Handler = &portalHTTPHandler{Handler: srv.Handler, router: router}
	return srv, nil
}

type portalHTTPHandler struct {
	stdhttp.Handler
	router *mux.Router
}

func closePortalFallback(router *mux.Router) {
	router.NotFoundHandler = stdhttp.HandlerFunc(portalNotFound)
	router.MethodNotAllowedHandler = stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		apicontract.ErrorEncoder(w, r, errors.New(stdhttp.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不受支持"))
	})
}

func portalNotFound(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	apicontract.ErrorEncoder(w, r, errors.NotFound("NOT_FOUND", "资源不存在"))
}
