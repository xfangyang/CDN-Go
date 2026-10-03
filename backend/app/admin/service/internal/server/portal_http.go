package server

import (
	"fmt"
	stdhttp "net/http"

	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/rpc"
	"google.golang.org/protobuf/proto"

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
	router, ok := srv.Handler.(*mux.Router)
	if !ok {
		return nil, fmt.Errorf("REST transport must expose the actual mux, received %T", srv.Handler)
	}
	closePortalFallback(router)
	srv.Handler = inventory.Capture(router)
	if cors != nil {
		options := []handlers.CORSOption{handlers.AllowedHeaders(cors.Headers), handlers.AllowedMethods(cors.Methods), handlers.AllowedOrigins(cors.Origins)}
		if cors.GetAllowCredentials() {
			options = append(options, handlers.AllowCredentials())
		}
		srv.Handler = handlers.CORS(options...)(srv.Handler)
	}
	return srv, nil
}

func closePortalFallback(router *mux.Router) {
	router.NotFoundHandler = stdhttp.NotFoundHandler()
	router.MethodNotAllowedHandler = stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
	})
}
