package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bootstrapSSE "github.com/tx7do/kratos-bootstrap/transport/sse"
	sseServer "github.com/tx7do/kratos-transport/transport/sse"

	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
)

// SSEServer 固定启动前的处理器集合 / Owns the listener lifecycle. Upstream Start adds a methodless route
// after startup validation; serving the embedded HTTP server keeps the validated
// handler set immutable instead.
type SSEServer struct {
	*sseServer.Server
	listener net.Listener
}

func (s *SSEServer) Start(ctx context.Context) error {
	s.BaseContext = func(net.Listener) context.Context { return ctx }
	err := s.Serve(s.listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *SSEServer) Stop(ctx context.Context) error {
	err := s.Server.Stop(ctx)
	return errors.Join(err, s.CloseListener())
}

// CloseListener 在初始化失败时释放监听器 / Also releases listeners if later bootstrap fails.
func (s *SSEServer) CloseListener() error {
	err := s.listener.Close()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func SSEPath(ctx *bootstrap.Context) string {
	cfg := ctx.GetConfig().GetServer().GetSse()
	if cfg == nil {
		return ""
	}
	if cfg.GetPath() == "" {
		return "/events"
	}
	return cfg.GetPath()
}

// NewSseServer 在启动前登记全部 SSE 处理器 / Registers the complete SSE handler set before serving.
func NewSseServer(ctx *bootstrap.Context, internalMessageService *service.InternalMessageService,
	checker auth.AccessTokenChecker, engine authzEngine.Authorizer, registry *routepolicy.Registry,
	inventory *routepolicy.HTTPRoutes) (*SSEServer, error) {
	cfg := ctx.GetConfig().GetServer().GetSse()
	if cfg == nil {
		return nil, nil
	}
	path := SSEPath(ctx)
	route, ok := registry.Lookup(http.MethodGet, path)
	if !ok || route.Public || route.Permission != "sys:access_backend" || route.Portal != routepolicy.PortalAdmin {
		return nil, fmt.Errorf("SSE route must declare admin sys:access_backend permission")
	}
	network, address := cfg.GetNetwork(), cfg.GetAddr()
	if network == "" {
		network = "tcp"
	}
	if address == "" {
		address = ":0"
	}
	listener, err := net.Listen(network, address)
	if err != nil {
		return nil, err
	}
	srv := bootstrapSSE.NewSseServer(cfg,
		sseServer.WithListener(listener),
		sseServer.WithTokenExtractor(headerSSEToken),
		sseServer.WithAuthorizeFunc(authorizeSSE(checker, engine, route)),
		sseServer.WithSubscriberFunction(internalMessageService.HandleSubscribe),
	)
	result := &SSEServer{Server: srv, listener: listener}
	srv.ReadHeaderTimeout = 5 * time.Second
	router := mux.NewRouter()
	closePortalFallback(router)
	router.HandleFunc(path, srv.ServeHTTP).Methods(http.MethodGet, http.MethodOptions)
	// 上游私有路由器不参与服务 / The old private router is never served, including during Start.
	srv.Handler = inventory.Capture(router)
	internalMessageService.RegisterInternalMessagePublisher(srv)
	return result, nil
}

func headerSSEToken(r *http.Request) string {
	// U-005：拒绝网址中的凭据 / URL credentials are never accepted, even alongside a valid header.
	if r.URL.Query().Has("token") || r.URL.Query().Has("access_token") {
		return ""
	}
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return ""
	}
	parts := strings.Fields(headers[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

func authorizeSSE(checker auth.AccessTokenChecker, engine authzEngine.Authorizer, route routepolicy.Route) sseServer.AuthorizeFunc {
	return func(r *http.Request, token string) error {
		// 再次检查来源以免其它调用者绕过 / Re-extract to prevent alternate callers from injecting tokens.
		if checker == nil || token == "" || token != headerSSEToken(r) {
			return auth.ErrMissingBearerToken
		}
		valid, payload := checker.IsValidAccessToken(r.Context(), token, false)
		if !valid || payload == nil {
			return auth.ErrAccessTokenExpired
		}
		stream := r.URL.Query()["stream"]
		if len(stream) != 1 || payload.GetUserId() == 0 || stream[0] != strconv.FormatUint(uint64(payload.GetUserId()), 10) {
			return sseServer.ErrForbidden
		}
		if engine == nil {
			return sseServer.ErrForbidden
		}
		for _, role := range payload.GetRoles() {
			allowed, err := engine.IsAuthorized(r.Context(), authzEngine.Subject(role), authzEngine.Action(route.Method), authzEngine.Resource(route.Path), authzEngine.Project(strconv.FormatUint(uint64(payload.GetTenantId()), 10)))
			if err != nil {
				return errors.Join(sseServer.ErrForbidden, err)
			}
			if allowed {
				return nil
			}
		}
		return sseServer.ErrForbidden
	}
}
