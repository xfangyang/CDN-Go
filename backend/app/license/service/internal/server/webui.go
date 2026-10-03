package server

import (
	"fmt"
	"io/fs"
	"net/http"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/mux"

	"cdn-go/pkg/webui"
)

func mountWebUI(server *kratoshttp.Server, source fs.FS) error {
	if source == nil {
		return fmt.Errorf("license web UI requires embedded files")
	}
	transport, ok := server.Handler.(*portalHTTPHandler)
	if !ok {
		return fmt.Errorf("license web UI requires the isolated portal mux")
	}
	files, err := fs.Sub(source, "web/license")
	if err != nil {
		return err
	}
	portal, err := webui.New(files, webui.Options{BasePath: "/", ReservedPrefixes: []string{"/admin", "/user"}})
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
	// 路径匹配先于方法，保留 API 的 404/405 语义。 / Match paths before methods to preserve API 404/405 semantics.
	transport.router.Path("/{web_path:.*}").MatcherFunc(func(r *http.Request, _ *mux.RouteMatch) bool {
		return portal.Accepts(r) && !existing(r)
	}).Methods(http.MethodGet, http.MethodHead).Handler(portal)
	return nil
}
