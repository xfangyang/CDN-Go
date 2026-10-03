// Package diagnostics 在独立回环端口提供可选诊断。 / Package diagnostics serves optional profiles on a dedicated loopback listener.
package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2/transport"
)

const DefaultAddress = "127.0.0.1:6060"

var _ transport.Server = (*Server)(nil)

// Server 不与门户共享处理器或监听端口。 / Server never shares a handler or listener with a public portal.
type Server struct {
	address  string
	http     *http.Server
	mu       sync.Mutex
	listener net.Listener
	stopped  bool
}

// New 在关闭诊断时也校验监听地址。 / New validates the bind address even while diagnostics are disabled.
func New(enabled bool, address string) (*Server, error) {
	if address == "" {
		address = DefaultAddress
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid diagnostics address: %w", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" {
		return nil, fmt.Errorf("diagnostics address must use a literal loopback IP")
	}
	if _, err = strconv.ParseUint(port, 10, 16); err != nil {
		return nil, fmt.Errorf("invalid diagnostics port: %w", err)
	}
	if !enabled {
		return nil, nil
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/{$}", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	for _, profile := range []string{"allocs", "block", "goroutine", "heap", "mutex", "threadcreate"} {
		mux.Handle("GET /debug/pprof/"+profile, pprof.Handler(profile))
	}
	return &Server{
		address: address,
		http:    &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second},
	}, nil
}

// Start 阻塞运行并向应用返回监听错误。 / Start blocks while serving and returns listener failures to the application.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.stopped || s.listener != nil {
		s.mu.Unlock()
		return fmt.Errorf("diagnostics server is already started or stopped")
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.address)
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("listen for diagnostics: %w", err)
	}
	s.listener = listener
	s.mu.Unlock()

	if err = s.http.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve diagnostics: %w", err)
	}
	return nil
}

func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	if err := s.http.Shutdown(ctx); err != nil {
		return errors.Join(fmt.Errorf("stop diagnostics: %w", err), s.http.Close())
	}
	return nil
}
