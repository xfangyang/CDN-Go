package diagnostics

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// M0-03 / U-005：默认关闭，关闭时也拒绝不安全地址。 / Diagnostics default to off and reject unsafe addresses even while disabled.
func TestNew_M0_03_DisabledAndLoopbackValidation(t *testing.T) {
	server, err := New(false, "")
	require.NoError(t, err)
	require.Nil(t, server)
	server, err = New(true, "")
	require.NoError(t, err)
	assert.Equal(t, DefaultAddress, server.address)
	assert.Positive(t, server.http.ReadHeaderTimeout)
	for _, address := range []string{"127.0.0.1:0", "127.0.0.2:6060", "[::1]:6060"} {
		_, err = New(true, address)
		require.NoError(t, err, address)
	}
	for _, enabled := range []bool{false, true} {
		for _, address := range []string{":6060", "0.0.0.0:6060", "[::]:6060", "192.0.2.1:6060", "localhost:6060", "127.0.0.1", "127.0.0.1:", "127.0.0.1:65536", "127.0.0.1:http", "[::1%lo0]:6060"} {
			server, err = New(enabled, address)
			require.Error(t, err, "enabled=%t address=%s", enabled, address)
			assert.Nil(t, server)
		}
	}
}

// M0-03 / U-005：独立路由只提供显式的标准 GET 诊断入口。 / The private mux exposes only explicit standard GET pprof endpoints.
func TestServer_M0_03_IsolatedHandlers(t *testing.T) {
	server, err := New(true, "127.0.0.1:0")
	require.NoError(t, err)
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/cmdline", "/debug/pprof/symbol", "/debug/pprof/allocs", "/debug/pprof/block", "/debug/pprof/goroutine", "/debug/pprof/heap", "/debug/pprof/mutex", "/debug/pprof/threadcreate"} {
		response := httptest.NewRecorder()
		server.http.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusOK, response.Code, path)
	}
	for _, path := range []string{"/", "/api/admin/v1/users", "/debug/heap", "/debug/pprof/unknown"} {
		response := httptest.NewRecorder()
		server.http.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusNotFound, response.Code, path)
	}
	response := httptest.NewRecorder()
	server.http.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/debug/pprof/heap", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, response.Code)
	// 仅验证注册，避免测试启动进程级性能采样。 / Verify registration without starting process-wide profiling in tests.
	mux, ok := server.http.Handler.(*http.ServeMux)
	require.True(t, ok)
	for _, path := range []string{"/debug/pprof/profile", "/debug/pprof/trace"} {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, "GET "+path, pattern)
	}
}

// M0-03 / U-005：独立监听器可真实启动和停止。 / The dedicated listener starts and stops through the transport lifecycle.
func TestServer_M0_03_StartStop(t *testing.T) {
	server, err := New(true, "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- server.Start(context.Background()) }()
	t.Cleanup(func() { require.NoError(t, server.Stop(context.Background())) })
	var address string
	require.Eventually(t, func() bool {
		server.mu.Lock()
		defer server.mu.Unlock()
		if server.listener == nil {
			return false
		}
		address = server.listener.Addr().String()
		return true
	}, 5*time.Second, time.Millisecond)
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get("http://" + address + "/debug/pprof/")
	require.NoError(t, err)
	defer response.Body.Close()
	_, err = io.Copy(io.Discard, response.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode)
	require.NoError(t, server.Stop(context.Background()))
	require.NoError(t, <-done)
	assert.Error(t, server.Start(context.Background()), "a stopped server must not silently reopen")
}

// M0-03 / U-005：端口绑定失败阻止启动。 / Listener binding errors fail application startup.
func TestServer_M0_03_ListenFailure(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer occupied.Close()
	server, err := New(true, occupied.Addr().String())
	require.NoError(t, err)
	require.Error(t, server.Start(context.Background()))
	require.NoError(t, server.Stop(context.Background()))
}
