package server

import (
	"context"
	"fmt"
	"net/http"

	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
)

type streamRequestContext struct{}

// MountSSE 将流挂入同源门户；保留客户端取消而绕过普通 RPC 的短超时。 / Mount streams on the portal, preserving client cancellation without the RPC timeout.
func MountSSE(portal *kratosHTTP.Server, streams *SSEServer) error {
	if streams == nil {
		return nil
	}
	wrapper, ok := portal.Handler.(*portalHTTPHandler)
	if !ok {
		return fmt.Errorf("SSE requires the isolated portal HTTP handler")
	}
	next := wrapper.Handler
	wrapper.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == streams.path {
			r = r.WithContext(context.WithValue(r.Context(), streamRequestContext{}, r.Context()))
		}
		next.ServeHTTP(w, r)
	})
	handler := func(ctx kratosHTTP.Context) error {
		request := ctx.Request()
		if original, ok := request.Context().Value(streamRequestContext{}).(context.Context); ok {
			request = request.WithContext(original)
		}
		streams.Handler.ServeHTTP(ctx.Response(), request)
		return nil
	}
	portal.Route("/").GET(streams.path, handler)
	portal.Route("/").OPTIONS(streams.path, handler)
	return nil
}
