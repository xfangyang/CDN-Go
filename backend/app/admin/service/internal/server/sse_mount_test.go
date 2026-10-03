package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-transport/transport/sse"
	"google.golang.org/protobuf/types/known/durationpb"

	"cdn-go/pkg/routepolicy"
)

// M0-08 / R-AUTH-06：同源流保留鉴权，跨过 RPC 超时后仍可收消息，断连可取消。 / Same-origin streams retain authorization and outlive RPC deadlines without losing cancellation.
func TestM008MountedSSESurvivesRPCTimeout(t *testing.T) {
	streams, _ := newSSETestServer(t)
	cfg := routePolicyTestConfig()
	cfg.Server.Rest.Timeout = durationpb.New(10 * time.Millisecond)
	inventory := routepolicy.NewHTTPRoutes()
	portal, err := createPortalHTTPServer(cfg, inventory)
	require.NoError(t, err)
	require.NoError(t, MountSSE(portal, streams))
	endpoints, err := inventory.Endpoints()
	require.NoError(t, err)
	require.ElementsMatch(t, []routepolicy.Endpoint{{Method: "GET", Path: "/events"}, {Method: "OPTIONS", Path: "/events"}}, endpoints)
	network := httptest.NewServer(portal.Handler)
	defer network.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, network.URL+"/events?stream=42", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer test-only-admin")
	response, err := network.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	time.Sleep(40 * time.Millisecond)
	require.True(t, streams.TryPublish(ctx, "42", &sse.Event{Data: []byte("fake-after-rpc-timeout")}))
	scanner := bufio.NewScanner(response.Body)
	seen := false
	for scanner.Scan() {
		if scanner.Text() == "data: fake-after-rpc-timeout" || scanner.Text() == "data:fake-after-rpc-timeout" {
			seen = true
			break
		}
	}
	require.True(t, seen, "stream ended before receiving event: %v", scanner.Err())
	cancel()
	require.NoError(t, response.Body.Close())
	for _, path := range []string{"/events?stream=43", "/events?stream=42&token=fake"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer test-only-admin")
		recorder := httptest.NewRecorder()
		portal.Handler.ServeHTTP(recorder, req)
		require.Contains(t, []int{http.StatusForbidden, http.StatusUnauthorized}, recorder.Code)
	}
}
