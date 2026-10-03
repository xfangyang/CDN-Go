package server

import (
	"net/http"

	licensev1 "cdn-go/api/gen/go/license/admin/service/v1"
	"cdn-go/pkg/routepolicy"
)

// 健康接口及商店骨架公开，实际路由必须与此声明完全一致。 / The health endpoint and store shell are public, with exact inventory validation.
func newRouteRegistry() (*routepolicy.Registry, error) {
	return routepolicy.New([]routepolicy.Route{
		{Method: http.MethodGet, Path: "/healthz", Operation: licensev1.OperationHealthServiceHealth, Public: true, Portal: routepolicy.PortalPublic},
		{Method: http.MethodGet, Path: "/{web_path:.*}", Public: true, Portal: routepolicy.PortalPublic},
		{Method: http.MethodHead, Path: "/{web_path:.*}", Public: true, Portal: routepolicy.PortalPublic},
	})
}
