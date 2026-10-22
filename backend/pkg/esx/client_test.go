package esx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func fakeClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(h)
	t.Cleanup(server.Close)
	return &Client{HTTP: server.Client(), config: Config{URL: server.URL, Username: "TEST_ONLY_USER", Password: "TEST_ONLY_PASSWORD"}}
}
func TestM306ESFailureBoundaries(t *testing.T) {
	for _, address := range []string{"http://localhost:9200", "https://u:p@localhost:9200", "https://localhost/path", "https://localhost/?secret=TEST_ONLY", "https://localhost/#fragment"} {
		_, e := New(Config{URL: address, Username: "TEST_ONLY", Password: "TEST_ONLY", CAFile: "TEST_ONLY_MISSING"})
		require.Error(t, e)
	}
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/timeout" {
			<-r.Context().Done()
			return
		}
		if r.URL.Path == "/bad-json" {
			_, _ = io.WriteString(w, "TEST_ONLY_NOT_JSON")
			return
		}
		w.WriteHeader(403)
		_, _ = io.WriteString(w, "TEST_ONLY_REMOTE_SECRET")
	})
	e := c.request(t.Context(), "GET", "/denied", nil, nil)
	require.True(t, status(e, 403))
	require.NotContains(t, e.Error(), "TEST_ONLY_REMOTE_SECRET")
	e = c.request(t.Context(), "GET", "/bad-json", nil, new(map[string]any))
	require.ErrorContains(t, e, "ES_RESPONSE_INVALID")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	e = c.request(ctx, "GET", "/timeout", nil, nil)
	require.Error(t, e)
	require.True(t, errors.Is(e, context.DeadlineExceeded))
	require.Equal(t, "ES_TRANSPORT_FAILED", e.Error())
	e = c.Write(t.Context(), "cdn-access", strings.Repeat("a", 64), 1, []byte(`{}`))
	require.Error(t, e)
	e = c.Write(t.Context(), "cdn-stat-minute", "TEST_ONLY_INVALID_ID", 1, []byte(`{}`))
	require.Error(t, e)
	e = c.Write(t.Context(), "cdn-stat-minute", strings.Repeat("a", 64), 1, []byte(`{}`))
	require.ErrorContains(t, e, "ES_TIMESTAMP_REQUIRED")
}
func TestM306ESQueriesRejectPartialAndMalformedData(t *testing.T) {
	var response any = map[string]any{}
	c := fakeClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
	start := time.Now().Add(-time.Hour)
	end := time.Now()
	_, e := c.LatestPage(t.Context(), "cdn-node-metric", "1", start, end, "")
	require.Error(t, e)
	response = map[string]any{"timed_out": true, "aggregations": map[string]any{"current": map[string]any{"buckets": []any{}}}}
	_, e = c.LatestPage(t.Context(), "cdn-node-metric", "1", start, end, "")
	require.Error(t, e)
	response = map[string]any{"_shards": map[string]any{"failed": 1}, "aggregations": map[string]any{"current": map[string]any{"buckets": []any{}}}}
	_, e = c.LatestPage(t.Context(), "cdn-node-metric", "1", start, end, "")
	require.Error(t, e)
	response = map[string]any{"aggregations": map[string]any{"current": map[string]any{"buckets": []any{}}}}
	page, e := c.LatestPage(t.Context(), "cdn-node-metric", "1", start, end, "")
	require.NoError(t, e)
	require.Empty(t, page.Documents)
	_, e = c.LatestPage(t.Context(), "cdn-node-metric", "1", start, end, "TEST_ONLY_CURSOR")
	require.Error(t, e)
}
func TestM306ESDoesNotUseAnExistingDeletePolicy(t *testing.T) {
	c := fakeClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{policy: map[string]any{"policy": map[string]any{"phases": map[string]any{"delete": map[string]any{}}}}})
	})
	require.ErrorContains(t, c.Ensure(t.Context()), "ES_POLICY_DELETE_NOT_ALLOWED")
}
