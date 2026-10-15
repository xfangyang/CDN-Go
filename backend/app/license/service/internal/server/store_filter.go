package server

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/routepolicy"
	"github.com/gorilla/mux"
	engine "github.com/tx7do/kratos-authz/engine"
	"net/http"
	"strings"
)

// Store TLS, header-only sessions, portal and RBAC checks precede request decoding.
// 商店在读取正文前验证 TLS、头部会话、门户及权限；归属仍由业务事务复核。
func storeFilter(next http.Handler, router *mux.Router, registry *routepolicy.Registry, s *service.StoreServices, source SourceIPPolicy) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/license/store/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		reject := func(err error) { apicontract.ErrorEncoder(w, r, s.Error(err)) }
		var match mux.RouteMatch
		if !router.Match(r, &match) || match.Route == nil {
			next.ServeHTTP(w, r)
			return
		}
		path, err := match.Route.GetPathTemplate()
		if err != nil {
			reject(err)
			return
		}
		route, ok := registry.Lookup(r.Method, path)
		if !ok || (route.Portal != routepolicy.PortalUser && route.Portal != routepolicy.PortalPublic) {
			reject(biz.AdminError("FORBIDDEN"))
			return
		}
		if r.TLS == nil && !insecureClientHTTP() {
			reject(biz.ClientError("HTTPS_REQUIRED"))
			return
		}
		ip, err := source.Resolve(r)
		if err != nil {
			reject(biz.AdminError("INVALID_REQUEST"))
			return
		}
		ctx := service.WithClientContext(r.Context(), service.ClientContext{SourceIP: ip})
		if !route.Public {
			if len(r.Header.Values("Authorization")) != 1 {
				reject(biz.AdminError("UNAUTHENTICATED"))
				return
			}
			p, who, err := s.Auth.Authenticate(ctx, r.Header.Get("Authorization"))
			if err != nil {
				reject(err)
				return
			}
			_, roles, err := s.Auth.Roles(ctx, p.ID)
			if err != nil {
				reject(err)
				return
			}
			if s.Authorizer.Engine().Name() == "deny-all" {
				reject(authorizer.ErrUnavailable)
				return
			}
			allowed := false
			for _, role := range roles {
				yes, err := s.Authorizer.Engine().IsAuthorized(ctx, engine.Subject(role), engine.Action(route.Method), engine.Resource(route.Path), "license")
				if err != nil {
					reject(err)
					return
				}
				allowed = allowed || yes
			}
			if !allowed {
				reject(biz.AdminError("FORBIDDEN"))
				return
			}
			ctx = service.WithStoreIdentity(ctx, p, who)
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
