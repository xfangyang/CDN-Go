package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/gorilla/mux"
	authzEngine "github.com/tx7do/kratos-authz/engine"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bootstrapSSE "github.com/tx7do/kratos-bootstrap/transport/sse"
	sseServer "github.com/tx7do/kratos-transport/transport/sse"

	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/apicontract"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
	"github.com/go-kratos/kratos/v2/log"
)

// SSEServer 只持有消息流，不自行监听网络端口。 / Own streams without a separate network listener.
type SSEServer struct {
	*sseServer.Server
	path     string
	stopOnce sync.Once
	stopErr  error
}

// noSSEListener 阻止上游构造器自行监听；HTTP 完全由门户拥有。 / Prevent the upstream constructor from opening a socket; the portal owns HTTP.
type noSSEListener struct{}

func (noSSEListener) Accept() (net.Conn, error) { return nil, net.ErrClosed }
func (noSSEListener) Close() error              { return nil }
func (noSSEListener) Addr() net.Addr            { return &net.TCPAddr{} }

// Start 不调用会新增隐藏路由的上游 Start。 / Never call upstream Start, which changes routes and opens a listener.
func (s *SSEServer) Start(context.Context) error { return nil }

// Stop 可由生命周期和构造回滚重复调用。 / Stop is safe for both lifecycle shutdown and construction rollback.
func (s *SSEServer) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() { s.stopErr = s.Server.Stop(ctx) })
	return s.stopErr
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
	checker auth.AccessTokenChecker, engine authzEngine.Authorizer, registry *routepolicy.Registry) (*SSEServer, error) {
	cfg := ctx.GetConfig().GetServer().GetSse()
	if cfg == nil {
		return nil, nil
	}
	path := SSEPath(ctx)
	route, ok := registry.Lookup(http.MethodGet, path)
	if !ok || route.Public || route.Permission != "sys:access_backend" || route.Portal != routepolicy.PortalAdmin {
		return nil, fmt.Errorf("SSE route must declare admin sys:access_backend permission")
	}
	srv := bootstrapSSE.NewSseServer(cfg,
		sseServer.WithListener(noSSEListener{}),
		sseServer.WithCORSAllowOrigin("*"),
		sseServer.WithTokenExtractor(headerSSEToken),
		sseServer.WithSubscriberFunction(internalMessageService.HandleSubscribe),
	)
	result := &SSEServer{Server: srv, path: path}
	srv.ReadHeaderTimeout = 5 * time.Second
	router := mux.NewRouter()
	closePortalFallback(router)
	// M0-04：在流响应开始前统一编码认证错误 / Encode authentication failures before starting the SSE stream.
	authorize := authorizeSSE(checker, engine, route)
	router.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodGet {
			if err := authorize(r, headerSSEToken(r)); err != nil {
				if errors.Is(err, sseServer.ErrForbidden) {
					err = kerrors.Forbidden("FORBIDDEN", "没有访问权限").WithCause(err)
				}
				apicontract.ErrorEncoder(w, r, err)
				return
			}
		}
		if r.Method == http.MethodOptions {
			srv.ServeHTTP(w, r)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			apicontract.ErrorEncoder(w, r, kerrors.InternalServer("INTERNAL_SERVER_ERROR", "当前连接不支持消息流"))
			return
		}
		srv.ServeHTTP(&sseContractWriter{ResponseWriter: w, flusher: flusher, request: r}, r)
	}).Methods(http.MethodGet, http.MethodOptions)
	// 上游私有路由器不参与服务 / The old private router is never served, including during Start.
	srv.Handler = router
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
		ctx := appjwt.WithAudience(r.Context(), appjwt.AudienceAdmin)
		valid, payload := checker.IsValidAccessToken(ctx, token, false)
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
				return err
			}
			if allowed {
				return nil
			}
		}
		return sseServer.ErrForbidden
	}
}

// M0-04：保留流刷新能力，将上游开始流之前的错误转换为公共格式 / Keep streaming flush support and normalize upstream pre-stream errors.
type sseContractWriter struct {
	http.ResponseWriter
	flusher         http.Flusher
	request         *http.Request
	started, failed bool
}

func (w *sseContractWriter) WriteHeader(code int) {
	if w.started {
		return
	}
	w.started = true
	if code >= http.StatusBadRequest {
		w.failed = true
		w.Header().Del("Connection")
		apicontract.ErrorEncoder(w.ResponseWriter, w.request, kerrors.New(code, "INTERNAL_SERVER_ERROR", "消息流暂时不可用"))
		return
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *sseContractWriter) Write(value []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.failed {
		// 上游诊断不写到客户端；该分支只接收固定版本的 SSE 服务错误 / Log upstream SSE diagnostics rather than appending them to the JSON response.
		log.Errorf("SSE transport error: %s", value)
		return len(value), nil
	}
	return w.ResponseWriter.Write(value)
}
func (w *sseContractWriter) Flush() {
	if !w.failed {
		w.flusher.Flush()
	}
}
