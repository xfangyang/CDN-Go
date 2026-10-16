package server

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	stdhttp "net/http"
	"time"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/tx7do/kratos-bootstrap/rpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	licensev1 "cdn-go/api/gen/go/license/admin/service/v1"
	clientv1 "cdn-go/api/gen/go/license/client/service/v1"
	storev1 "cdn-go/api/gen/go/license/store/service/v1"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/apicontract"
	idempotencyMiddleware "cdn-go/pkg/middleware/idempotency"
	"cdn-go/pkg/routepolicy"
)

// NewRestServer 登记健康探针和公开门户，启动前核验真实 mux 的完整路由。 / Register the health probe and public portal, then validate the complete actual mux.
func NewRestServer(ctx *bootstrap.Context, health *service.HealthService, source fs.FS, clients ...ClientOptions) (*http.Server, error) {
	if ctx == nil || health == nil {
		return nil, fmt.Errorf("license REST context and health service are required")
	}
	if len(clients) > 1 || (len(clients) == 1 && clients[0].Service == nil) {
		return nil, fmt.Errorf("invalid license client options")
	}
	seller := len(clients) == 1 && clients[0].Seller != nil
	store := len(clients) == 1 && clients[0].Store != nil
	if store && !seller {
		return nil, fmt.Errorf("store requires seller authorization services")
	}
	registry, err := newRouteRegistry(len(clients) == 1, seller, store)
	if err != nil {
		return nil, err
	}
	inventory := routepolicy.NewHTTPRoutes()
	server, err := createRestServer(ctx.GetConfig(), inventory, publicRouteMiddleware(registry), idempotencyMiddleware.Server())
	if err != nil {
		return nil, err
	}
	licensev1.RegisterHealthServiceHTTPServer(server, health)
	if len(clients) == 1 {
		clientv1.RegisterClientServiceHTTPServer(server, clients[0].Service)

		http.ResponseEncoder(clientResponseEncoder)(server)
	}
	if seller {
		s := clients[0].Seller
		licensev1.RegisterSellerAuthServiceHTTPServer(server, &service.SellerAuthService{S: s})
		licensev1.RegisterCustomerServiceHTTPServer(server, &service.CustomerService{S: s})
		licensev1.RegisterTemplateServiceHTTPServer(server, &service.TemplateService{S: s})
		licensev1.RegisterLicenseServiceHTTPServer(server, &service.LicenseService{S: s})
		licensev1.RegisterCheckEventServiceHTTPServer(server, &service.CheckEventService{S: s})
		licensev1.RegisterChangeLogServiceHTTPServer(server, &service.ChangeLogService{S: s})
		licensev1.RegisterOverviewServiceHTTPServer(server, &service.OverviewService{S: s})
		licensev1.RegisterPermissionServiceHTTPServer(server, &service.PermissionService{S: s})
		licensev1.RegisterMenuServiceHTTPServer(server, &service.MenuService{S: s})
	}
	if store {
		s := clients[0].Store
		releases := clients[0].Releases
		licensev1.RegisterReleaseServiceHTTPServer(server, &service.ReleaseService{S: releases})
		storev1.RegisterDownloadServiceHTTPServer(server, &service.StoreDownloadService{S: releases})
		clientv1.RegisterDownloadServiceHTTPServer(server, &service.DownloadService{S: releases})
		mountDownloads(server, releases)
		storev1.RegisterStoreAuthServiceHTTPServer(server, &service.StoreAuthService{S: s})
		storev1.RegisterStoreCatalogServiceHTTPServer(server, &service.StoreCatalogService{S: s})
		storev1.RegisterStoreOrderServiceHTTPServer(server, &service.StoreOrderService{S: s})
		storev1.RegisterStoreLicenseServiceHTTPServer(server, &service.StoreLicenseService{S: s})
		storev1.RegisterSelfServiceHTTPServer(server, &service.SelfService{S: s})
		licensev1.RegisterStoreSettingServiceHTTPServer(server, &service.StoreSettingService{S: s})
		licensev1.RegisterStoreAccountServiceHTTPServer(server, &service.StoreAccountService{S: s})
		licensev1.RegisterPaymentWalletServiceHTTPServer(server, &service.PaymentWalletService{S: s})
		licensev1.RegisterStorePackageServiceHTTPServer(server, &service.StorePackageService{S: s})
		licensev1.RegisterOrderServiceHTTPServer(server, &service.OrderService{S: s})
	}
	if err = mountWebUI(server, source); err != nil {
		return nil, err
	}
	if err = validateRoutes(registry, inventory); err != nil {
		return nil, err
	}
	router := server.Handler.(*portalHTTPHandler).router
	if seller {
		server.Handler = sellerFilter(server.Handler, router, registry, clients[0].Seller, clients[0].Source, clients[0].Releases)
	}
	if store {
		server.Handler = storeFilter(server.Handler, router, registry, clients[0].Store, clients[0].Source)
	}
	if len(clients) == 1 {
		server.Handler = clientFilter(server.Handler, clients[0])
		if store {
			server.Handler = downloadFilter(server.Handler, clients[0].Source)
		}
	}
	return server, nil
}

func validateRoutes(registry *routepolicy.Registry, inventory *routepolicy.HTTPRoutes) error {
	routes, err := inventory.Endpoints()
	if err != nil {
		return err
	}
	return registry.ValidateRoutes(routes)
}

// createRestServer 保留上游 REST 配置，同时隔离全局 mux 和诊断入口。 / Preserve upstream REST transport settings while isolating the global mux and diagnostics.
func createRestServer(cfg *conf.Bootstrap, inventory *routepolicy.HTTPRoutes, ms ...middleware.Middleware) (*http.Server, error) {
	if cfg == nil || cfg.GetServer().GetRest() == nil {
		return nil, fmt.Errorf("license REST configuration is required")
	}
	copied := proto.Clone(cfg).(*conf.Bootstrap)
	cors := copied.Server.Rest.Cors
	copied.Server.Rest.Cors = nil
	copied.Server.Rest.EnablePprof = false
	copied.Server.Rest.EnableSwagger = false
	server, err := rpc.CreateRestServer(copied, ms...)
	if err != nil {
		return nil, err
	}
	http.ErrorEncoder(apicontract.ErrorEncoder)(server)
	http.RequestDecoder(strictLicenseJSON)(server)
	server.ReadHeaderTimeout = 5 * time.Second
	router, ok := server.Handler.(*mux.Router)
	if !ok {
		return nil, fmt.Errorf("license REST requires the actual mux router, received %T", server.Handler)
	}
	// 不把非法路径重定向到另一个门户。 / Never redirect an invalid path into another portal.
	router.SkipClean(true)
	router.NotFoundHandler = stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		apicontract.ErrorEncoder(w, r, errors.NotFound("NOT_FOUND", "资源不存在"))
	})
	router.MethodNotAllowedHandler = stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		apicontract.ErrorEncoder(w, r, errors.New(stdhttp.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不受支持"))
	})
	server.Handler = inventory.Capture(router)
	if cors != nil {
		options := []handlers.CORSOption{handlers.AllowedHeaders(cors.Headers), handlers.AllowedMethods(cors.Methods), handlers.AllowedOrigins(cors.Origins)}
		if cors.GetAllowCredentials() {
			options = append(options, handlers.AllowCredentials())
		}
		server.Handler = handlers.CORS(options...)(server.Handler)
	}
	server.Handler = &portalHTTPHandler{Handler: server.Handler, router: router}
	return server, nil
}

// Reject unknown money/ownership fields instead of silently accepting client-authoritative inputs.
// 金额和归属只能由服务端确定；未知字段直接拒绝，不静默忽略。
func strictLicenseJSON(r *stdhttp.Request, v any) error {
	message, ok := v.(proto.Message)
	if !ok {
		return http.DefaultRequestDecoder(r, v)
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return errors.BadRequest("INVALID_REQUEST", "请求正文无效").WithCause(err)
	}
	if len(raw) == 0 {
		return nil
	}
	if err = protojson.Unmarshal(raw, message); err != nil {
		return errors.BadRequest("INVALID_REQUEST", "请求正文无效").WithCause(err)
	}
	return nil
}

type portalHTTPHandler struct {
	stdhttp.Handler
	router *mux.Router
}

// publicRouteMiddleware 只放行显式声明的入口；open 客户端入口另经签名/激活码验证。 / Explicit open routes still require their dedicated client authentication.
func publicRouteMiddleware(registry *routepolicy.Registry) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, request any) (any, error) {
			tr, ok := transport.FromServerContext(ctx)
			if !ok {
				return nil, errors.Forbidden("UNDECLARED_ROUTE", "接口未声明公开访问")
			}
			httpTransport, ok := tr.(*http.Transport)
			if !ok || httpTransport.Request() == nil {
				return nil, errors.Forbidden("UNDECLARED_ROUTE", "接口未声明公开访问")
			}
			route, ok := registry.Lookup(httpTransport.Request().Method, httpTransport.PathTemplate())
			if !ok || (!route.Public && route.Portal != routepolicy.PortalAdmin && route.Portal != routepolicy.PortalUser) || (route.Portal != routepolicy.PortalPublic && route.Portal != routepolicy.PortalOpen && route.Portal != routepolicy.PortalAdmin && route.Portal != routepolicy.PortalUser) || route.Operation != httpTransport.Operation() {
				return nil, errors.Forbidden("UNDECLARED_ROUTE", "接口未声明公开访问")
			}
			return next(ctx, request)
		}
	}
}
