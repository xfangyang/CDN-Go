package esx

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const testNodeKeyName = "cdn-go-node-7-00000000-0000-4000-8000-000000000007"

func TestM307NodeKeyFixedPrivilegesAndExactRevocation(t *testing.T) {
	var created, revoked, checked bool
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if r.Method != "GET" {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		}
		switch r.Method {
		case "POST":
			created = true
			expected, e := json.Marshal(map[string]any{"cdn_node": NodeKeyRole()})
			require.NoError(t, e)
			require.JSONEq(t, string(expected), string(body["role_descriptors"]))
			require.Len(t, body, 2)
			_ = json.NewEncoder(w).Encode(NodeKey{ID: "TEST_ONLY_ID", Name: testNodeKeyName, APIKey: "TEST_ONLY_KEY"})
		case "DELETE":
			revoked = true
			require.JSONEq(t, `{"name":"`+testNodeKeyName+`","owner":true}`, mustJSON(t, body))
			_, _ = w.Write([]byte(`{"error_count":0,"invalidated_api_keys":["TEST_ONLY_ID"]}`))
		case "GET":
			checked = true
			require.Equal(t, testNodeKeyName, r.URL.Query().Get("name"))
			require.Equal(t, "true", r.URL.Query().Get("owner"))
			_, _ = w.Write([]byte(`{"api_keys":[{"name":"` + testNodeKeyName + `","invalidated":true}]}`))
		default:
			t.Fatal("unexpected method")
		}
	})
	key, e := c.CreateNodeKey(t.Context(), testNodeKeyName)
	require.NoError(t, e)
	require.Equal(t, "TEST_ONLY_ID", key.ID)
	require.NoError(t, c.RevokeNodeKeyName(t.Context(), testNodeKeyName))
	require.True(t, created && revoked && checked)
	for _, name := range []string{"*", "cdn-go-node-7-*", testNodeKeyName + "?owner=false", "TEST_ONLY_OTHER_OWNER"} {
		_, e = c.CreateNodeKey(t.Context(), name)
		require.Error(t, e)
		require.Error(t, c.RevokeNodeKeyName(t.Context(), name))
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, e := json.Marshal(v)
	require.NoError(t, e)
	return string(raw)
}

func TestM307NodeKeyRefusesMalformedSecretAndUnconfirmedRevoke(t *testing.T) {
	var reply = `{"name":"` + testNodeKeyName + `","id":"TEST_ONLY_ID","api_key":"TEST_ONLY_SECRET\n"}`
	c := fakeClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(reply)) })
	_, e := c.CreateNodeKey(t.Context(), testNodeKeyName)
	require.ErrorContains(t, e, "ES_NODE_KEY_RESPONSE_INVALID")
	require.NotContains(t, e.Error(), "TEST_ONLY_SECRET")
	reply = `{"error_count":1}`
	require.ErrorContains(t, c.RevokeNodeKeyName(t.Context(), testNodeKeyName), "REVOCATION_FAILED")
	reply = `{"error_count":0,"api_keys":[{"name":"` + testNodeKeyName + `","invalidated":false}]}`
	require.ErrorContains(t, c.RevokeNodeKeyName(t.Context(), testNodeKeyName), "UNCONFIRMED")
}

func TestM307LogStreamsHaveStrictMappingAndNoDeleteDefaults(t *testing.T) {
	var streams []string
	created := map[string]bool{}
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.Contains(r.URL.Path, "/_settings"):
			index := strings.Split(r.URL.Path, "/")[1]
			_ = json.NewEncoder(w).Encode(map[string]any{index: map[string]any{"settings": map[string]any{"index.lifecycle.name": policy}}})
		case r.Method == "GET" && created[strings.TrimPrefix(r.URL.Path, "/_data_stream/")]:
			stream := strings.TrimPrefix(r.URL.Path, "/_data_stream/")
			_ = json.NewEncoder(w).Encode(map[string]any{"data_streams": []any{map[string]any{"name": stream, "indices": []any{map[string]any{"index_name": ".ds-" + stream + "-TEST_ONLY"}}}}})
		case r.Method == "GET":
			w.WriteHeader(404)
		case strings.HasPrefix(r.URL.Path, "/_data_stream/"):
			require.Zero(t, r.ContentLength)
			streams = append(streams, strings.TrimPrefix(r.URL.Path, "/_data_stream/"))
			created[strings.TrimPrefix(r.URL.Path, "/_data_stream/")] = true
			_, _ = w.Write([]byte(`{"acknowledged":true}`))
		default:
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.NotContains(t, mustJSON(t, body), `"delete"`)
			require.NotContains(t, mustJSON(t, body), `"7d"`)
			_, _ = w.Write([]byte(`{"acknowledged":true}`))
		}
	})
	require.NoError(t, c.EnsureNodeLogStreams(t.Context()))
	require.Equal(t, []string{"cdn-access", "cdn-stream-access", "cdn-waf"}, streams)
	for _, stream := range streams {
		raw := mustJSON(t, NodeLogTemplate(stream))
		require.Contains(t, raw, `"dynamic":"strict"`)
		require.Contains(t, raw, `"flattened"`)
		require.NotContains(t, raw, `"delete"`)
	}
}

func TestM307LogStreamsRejectUnsafeExistingTemplate(t *testing.T) {
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/_ilm/") {
			_ = json.NewEncoder(w).Encode(map[string]any{policy: map[string]any{"policy": map[string]any{"phases": map[string]any{"hot": map[string]any{"actions": map[string]any{}}}}}})
			return
		}
		require.Equal(t, "GET", r.Method, "an unsafe existing template must never be overwritten")
		_ = json.NewEncoder(w).Encode(map[string]any{"index_templates": []any{map[string]any{"name": "cdn-access-m3-v1", "index_template": map[string]any{"index_patterns": []string{"cdn-*"}, "template": map[string]any{"mappings": map[string]any{"dynamic": "strict"}, "settings": map[string]any{"index.lifecycle.name": "TEST_ONLY_DELETE_POLICY"}}}}}})
	})
	require.ErrorContains(t, c.EnsureNodeLogStreams(t.Context()), "ES_NODE_LOG_TEMPLATE_INVALID")
}

// M9-01: the master may reach Elasticsearch on a local address while nodes are given
// the public one; both are plain https origins.
func TestM901NodeEndpointAddress(t *testing.T) {
	ca := filepath.Join(t.TempDir(), "ca.pem")
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	require.NoError(t, os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600))
	config := Config{URL: "https://127.0.0.1:9200", CAFile: ca, Username: "TEST ONLY", Password: "TEST ONLY"}
	for node, want := range map[string]string{"": "https://127.0.0.1:9200", "https://192.0.2.10:9200/": "https://192.0.2.10:9200"} {
		config.NodeURL = node
		client, err := New(config)
		require.NoError(t, err)
		address, raw, err := client.NodeEndpoint()
		require.NoError(t, err)
		require.Equal(t, want, address)
		require.NotEmpty(t, raw)
		client.Close()
	}
	for _, bad := range []string{"http://192.0.2.10:9200", "https://user@192.0.2.10:9200", "https://192.0.2.10:9200/path"} {
		config.NodeURL = bad
		_, err := New(config)
		require.Error(t, err, bad)
	}
}
