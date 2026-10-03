package server

import (
	"fmt"
	"io/fs"
	"net/http"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/mux"

	"cdn-go/pkg/webui"
)

// MountWebUI 在 API 和 SSE 之后挂载两个公开门户；调用后仍须核验真实路由清单。 / Mount public portals after API and SSE routes, before validating the actual inventory.
func MountWebUI(server *kratoshttp.Server, source fs.FS) error {
	if server == nil || source == nil {
		return fmt.Errorf("master web UI requires a REST server and embedded files")
	}
	transport, ok := server.Handler.(*portalHTTPHandler)
	if !ok {
		return fmt.Errorf("master web UI requires the isolated portal mux")
	}
	adminFiles, err := fs.Sub(source, "web/admin")
	if err != nil {
		return err
	}
	admin, err := webui.New(adminFiles, webui.Options{BasePath: "/admin/", ReservedPrefixes: []string{"/v1", "/user", "/admin"}})
	if err != nil {
		return err
	}
	userFiles, err := fs.Sub(source, "web/user")
	if err != nil {
		return err
	}
	user, err := webui.New(userFiles, webui.Options{BasePath: "/", ReservedPrefixes: []string{"/admin"}})
	if err != nil {
		return err
	}
	existing, err := webui.ExistingPaths(transport.router)
	if err != nil {
		return err
	}
	webui.PreserveAPIMethodErrors(transport.router, existing)
	// 通配路由的尾斜杠属于 SPA 路径，不能被 mux 重定向删除。 / Preserve trailing slashes inside SPA wildcard paths.
	transport.router.StrictSlash(false)
	transport.router.Path("/admin").Methods(http.MethodGet, http.MethodHead).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := "/admin/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
	})
	// Matcher 必须先于 Methods：保留路径不参与静态方法匹配。 / Match portal paths before methods so reserved paths retain their API status.
	transport.router.Path("/admin/{web_path:.*}").MatcherFunc(func(r *http.Request, _ *mux.RouteMatch) bool {
		return admin.Accepts(r) && !existing(r)
	}).Methods(http.MethodGet, http.MethodHead).Handler(admin)
	transport.router.Path("/{web_path:.*}").MatcherFunc(func(r *http.Request, _ *mux.RouteMatch) bool {
		return user.Accepts(r) && !existing(r)
	}).Methods(http.MethodGet, http.MethodHead).Handler(user)
	return nil
}
