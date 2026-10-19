package server

import (
	"net/http"

	licensev1 "cdn-go/api/gen/go/license/admin/service/v1"
	clientv1 "cdn-go/api/gen/go/license/client/service/v1"
	"cdn-go/pkg/routepolicy"
)

// 健康接口及商店骨架公开，实际路由必须与此声明完全一致。 / The health endpoint and store shell are public, with exact inventory validation.
func newRouteRegistry(clients ...bool) (*routepolicy.Registry, error) {
	routes := []routepolicy.Route{
		{Method: http.MethodGet, Path: "/healthz", Operation: licensev1.OperationHealthServiceHealth, Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
		{Method: http.MethodGet, Path: "/{web_path:.*}", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
		{Method: http.MethodHead, Path: "/{web_path:.*}", Public: true, Portal: routepolicy.PortalPublic, License: routepolicy.LicenseRead},
	}
	if len(clients) > 0 && clients[0] {
		routes = append(routes, routepolicy.Route{Method: http.MethodPost, Path: activatePath, Operation: clientv1.OperationClientServiceActivate, Public: true, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseRecovery}, routepolicy.Route{Method: http.MethodPost, Path: checkPath, Operation: clientv1.OperationClientServiceCheck, Public: true, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseRecovery})
	}
	if len(clients) > 1 && clients[1] {
		routes = append(routes, sellerRoutes()...)
	}
	if len(clients) > 2 && clients[2] {
		routes = append(routes, storeRoutes()...)
		routes = append(routes, releaseRoutes()...)
	}
	return routepolicy.New(routes)
}
