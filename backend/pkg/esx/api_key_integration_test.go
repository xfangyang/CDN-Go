//go:build integration

package esx

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type m307ESPrivate struct {
	URL      string `json:"url"`
	CA       string `json:"ca_file"`
	Username string `json:"username"`
	Password string `json:"master_password"`
}

func m307NodeRequest(t *testing.T, c *Client, key *NodeKey, method, path string, body []byte) (int, []byte) {
	t.Helper()
	r, e := http.NewRequestWithContext(t.Context(), method, c.config.URL+path, bytes.NewReader(body))
	require.NoError(t, e)
	r.Header.Set("Authorization", "ApiKey "+base64.StdEncoding.EncodeToString([]byte(key.ID+":"+key.APIKey)))
	r.Header.Set("Content-Type", "application/json")
	response, e := c.HTTP.Do(r)
	require.NoError(t, e)
	defer func() { require.NoError(t, response.Body.Close()) }()
	raw, e := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	require.NoError(t, e)
	return response.StatusCode, raw
}

func TestM307RealNodeESKeys(t *testing.T) {
	path := os.Getenv("CDN_M307_ES_CONFIG")
	if path == "" {
		t.Skip("CDN_M307_ES_CONFIG is required for actual TLS ES")
	}
	raw, e := os.ReadFile(path)
	require.NoError(t, e)
	var config m307ESPrivate
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	c, e := New(Config{URL: config.URL, CAFile: config.CA, Username: config.Username, Password: config.Password})
	require.NoError(t, e)
	t.Cleanup(c.Close)
	require.NoError(t, c.EnsureNodeLogStreams(t.Context()))
	privatePath := filepath.Join(filepath.Dir(path), "node-key.json")
	var fixture struct {
		Current NodeKey `json:"current"`
		Revoked NodeKey `json:"revoked"`
		ID      string  `json:"document_id"`
	}
	if raw, e = os.ReadFile(privatePath); e == nil {
		require.NoError(t, json.Unmarshal(raw, &fixture))
		clear(raw)
		t.Log("reusing final original node key and retained ES documents")
	} else {
		require.True(t, os.IsNotExist(e))
		name := "cdn-go-node-77-" + uuid.NewString()
		first, e := c.CreateNodeKey(t.Context(), name)
		require.NoError(t, e)
		fixture.Revoked = *first
		retained := false
		t.Cleanup(func() {
			if !retained {
				require.NoError(t, c.RevokeNodeKeyName(context.Background(), name))
				if fixture.Current.Name != "" {
					require.NoError(t, c.RevokeNodeKeyName(context.Background(), fixture.Current.Name))
				}
			}
		})
		fixture.ID = "TEST_ONLY_M307_" + uuid.NewString()
		for _, stream := range []string{"cdn-access", "cdn-stream-access", "cdn-waf"} {
			doc, e := json.Marshal(map[string]any{"@timestamp": time.Now().UTC().Format(time.RFC3339Nano), "request_id": fixture.ID, "node_id": 77, "user_id": 770, "client_ip": "192.0.2.77"})
			require.NoError(t, e)
			status, _ := m307NodeRequest(t, c, first, "PUT", "/"+stream+"/_create/"+fixture.ID+"?refresh=wait_for", doc)
			require.Equal(t, 201, status, "exact stream create_doc")
			status, _ = m307NodeRequest(t, c, first, "PUT", "/"+stream+"/_create/"+fixture.ID, doc)
			require.Equal(t, 409, status, "create_doc cannot replace an original document")
		}
		require.NoError(t, c.RevokeNodeKeyName(t.Context(), name))
		require.NoError(t, c.RevokeNodeKeyName(t.Context(), name))
		second, e := c.CreateNodeKey(t.Context(), "cdn-go-node-77-"+uuid.NewString())
		require.NoError(t, e)
		fixture.Current = *second
		require.NotEqual(t, fixture.Revoked.ID, fixture.Current.ID)
		raw, e = json.MarshalIndent(fixture, "", "  ")
		require.NoError(t, e)
		require.NoError(t, os.WriteFile(privatePath, raw, 0600))
		clear(raw)
		retained = true
	}
	for _, key := range []*NodeKey{&fixture.Revoked, &fixture.Current} {
		var response struct {
			Keys []struct {
				ID          string                    `json:"id"`
				Invalidated bool                      `json:"invalidated"`
				Roles       map[string]map[string]any `json:"role_descriptors"`
			} `json:"api_keys"`
		}
		require.NoError(t, c.request(t.Context(), "GET", "/_security/api_key?owner=true&name="+key.Name, nil, &response))
		require.Len(t, response.Keys, 1)
		require.Equal(t, key.ID, response.Keys[0].ID)
		require.Equal(t, key.ID == fixture.Revoked.ID, response.Keys[0].Invalidated)
		require.Len(t, response.Keys[0].Roles, 1)
		role := response.Keys[0].Roles["cdn_node"]
		require.Equal(t, []any{"monitor"}, role["cluster"])
		indices := role["indices"].([]any)
		require.Len(t, indices, 1)
		index := indices[0].(map[string]any)
		require.ElementsMatch(t, []any{"cdn-access", "cdn-stream-access", "cdn-waf"}, index["names"])
		require.Equal(t, []any{"create_doc"}, index["privileges"])
		require.Empty(t, role["applications"])
		require.Empty(t, role["run_as"])
		require.Equal(t, false, index["allow_restricted_indices"])
	}
	status, _ := m307NodeRequest(t, c, &fixture.Revoked, "GET", "/", nil)
	require.Equal(t, 401, status, "old key stays revoked after enabling with a new generation")
	for _, path := range []string{"/", "/_cluster/health", "/_nodes/stats"} {
		status, _ := m307NodeRequest(t, c, &fixture.Current, "GET", path, nil)
		require.Equal(t, 200, status, "U-007 approved cluster monitor")
	}
	for _, denied := range []struct{ method, path, body string }{
		{"GET", "/cdn-access/_search", ""},
		{"GET", "/cdn-waf/_doc/" + fixture.ID, ""},
		{"POST", "/cdn-access/_update/" + fixture.ID, `{"doc":{"action":"TEST_ONLY_FORBIDDEN"}}`},
		{"PUT", "/cdn-ban/_create/" + fixture.ID, `{"@timestamp":"2026-10-22T00:00:00Z"}`},
		{"PUT", "/TEST_ONLY_M307_FORBIDDEN_INDEX", `{}`},
		{"PUT", "/_data_stream/TEST_ONLY_M307_FORBIDDEN", ""},
		{"PUT", "/_index_template/cdn-access-m3-v1", `{"index_patterns":["TEST_ONLY_M307_*"],"template":{}}`},
		{"PUT", "/_ilm/policy/" + policy, `{"policy":{"phases":{"hot":{"actions":{}}}}}`},
		{"DELETE", "/_data_stream/cdn-waf", ""},
		{"POST", "/_security/api_key", `{"name":"TEST_ONLY_FORBIDDEN"}`},
	} {
		status, _ := m307NodeRequest(t, c, &fixture.Current, denied.method, denied.path, []byte(denied.body))
		require.Equal(t, 403, status, fmt.Sprintf("node privilege boundary %s %s", denied.method, denied.path))
	}
	for _, stream := range []string{"cdn-access", "cdn-stream-access", "cdn-waf"} {
		var result map[string]any
		require.NoError(t, c.request(t.Context(), "GET", "/"+stream+"/_search", map[string]any{"query": map[string]any{"ids": map[string]any{"values": []string{fixture.ID}}}}, &result))
		hits := result["hits"].(map[string]any)["hits"].([]any)
		require.Len(t, hits, 1)
		require.Equal(t, fixture.ID, hits[0].(map[string]any)["_source"].(map[string]any)["request_id"])
	}
	t.Log("actual TLS: exact three-stream create, duplicate409, monitor200, ten forbidden operations403, revoked401, original documents preserved")
}
