package server

import (
	"cdn-go/app/license/service/internal/auth"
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

// Authenticate and authorize before the generated JSON decoder. / 在框架解析正文前校验身份和权限。
func sellerFilter(next http.Handler, router *mux.Router, registry *routepolicy.Registry, s *service.SellerServices, source SourceIPPolicy, releases ...*service.ReleaseServices) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/license/admin/") {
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
		if !ok || route.Portal != routepolicy.PortalAdmin {
			next.ServeHTTP(w, r)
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
			p, err := s.Auth.Authenticate(ctx, r.Header.Get("Authorization"))
			if err != nil {
				reject(err)
				return
			}
			_, roles, err := s.AuthRoles(ctx, p.ID)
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
			ctx = auth.WithPrincipal(ctx, p)
		}
		limit := int64(1 << 20)
		if r.URL.Path == uploadPath && len(releases) == 1 {
			limit = releaseUploadLimit(releases[0])
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
