//go:build integration && m306_review

package esx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// M3-06: real 9.5.4 TLS/mapping/revision/rollover; no mock HTTP effects.
func TestM306RealTelemetryES(t *testing.T) {
	path := os.Getenv("CDN_M306_ES_CONFIG")
	if path == "" {
		t.Fatal("CDN_M306_ES_CONFIG required for real ES validation")
	}
	raw, e := os.ReadFile(path)
	require.NoError(t, e)
	var private struct {
		URL, Username  string
		CAFile         string `json:"ca_file"`
		MasterPassword string `json:"master_password"`
	}
	require.NoError(t, json.Unmarshal(raw, &private))
	c, e := New(Config{URL: private.URL, CAFile: private.CAFile, Username: private.Username, Password: private.MasterPassword})
	require.NoError(t, e)
	t.Cleanup(c.Close)
	sampleMinute := time.Now().UTC().Truncate(time.Minute)
	probeNode := "TEST_ONLY_M306_ES_" + time.Now().UTC().Format("20060102T150405.000000000")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	require.NoError(t, c.Ensure(ctx))
	require.NoError(t, c.Ensure(ctx))
	require.NoError(t, c.request(ctx, "POST", "/cdn-stat-minute/_delete_by_query?refresh=true", map[string]any{"query": map[string]any{"prefix": map[string]any{"node_id": "TEST_ONLY_M306_ES"}}}, nil)) // This test fixture only; production never deletes telemetry.
	_, e = c.WriteIndex(ctx, "cdn-stat-minute")
	require.NoError(t, e)
	idHash := sha256.Sum256([]byte("TEST_ONLY_M306_ES_REVISION" + probeNode))
	id := hex.EncodeToString(idHash[:])
	doc := func(requests int) []byte {
		b, err := json.Marshal(map[string]any{"@timestamp": sampleMinute.Format(time.RFC3339), "node_id": probeNode, "requests": requests})
		require.NoError(t, err)
		return b
	}
	require.NoError(t, c.Write(ctx, "cdn-stat-minute", id, 1, doc(1)))
	require.NoError(t, c.Write(ctx, "cdn-stat-minute", id, 2, doc(2)))
	require.NoError(t, c.Write(ctx, "cdn-stat-minute", id, 1, doc(1)))
	page, e := c.LatestPage(ctx, "cdn-stat-minute", probeNode, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), "")
	require.NoError(t, e)
	require.Len(t, page.Documents, 1)
	var result struct{ Requests, Revision int }
	require.NoError(t, json.Unmarshal(page.Documents[0], &result))
	require.Equal(t, 2, result.Requests)
	require.Equal(t, 2, result.Revision)
	require.NoError(t, c.request(ctx, "POST", "/cdn-stat-minute/_rollover", map[string]any{}, nil))
	// A lost first response or later revision keeps one logical row across rollover.
	reservedHash := sha256.Sum256([]byte("TEST_ONLY_M306_ES_RESERVED_BEFORE_ROLLOVER" + probeNode))
	reserved := hex.EncodeToString(reservedHash[:])
	require.NoError(t, c.Write(ctx, "cdn-stat-minute", reserved, 1, doc(3)))
	require.NoError(t, c.Write(ctx, "cdn-stat-minute", id, 3, doc(4)))
	var count struct{ Count int }
	require.NoError(t, c.request(ctx, "POST", "/cdn-stat-minute/_count", map[string]any{"query": map[string]any{"terms": map[string]any{"document_id": []string{id, reserved}}}}, &count))
	require.Equal(t, 4, count.Count)
	var policyResult map[string]struct {
		Policy struct {
			Phases map[string]json.RawMessage `json:"phases"`
		} `json:"policy"`
	}
	require.NoError(t, c.request(ctx, "GET", "/_ilm/policy/"+policy, nil, &policyResult))
	_, deleted := policyResult[policy].Policy.Phases["delete"]
	require.False(t, deleted)
	// A mapping failure is surfaced; source text/credentials aren't returned as an error.
	bad := []byte(`{"@timestamp":"2026-10-22T00:00:00Z","requests":"TEST_ONLY_INVALID_INTEGER"}`)
	e = c.Write(ctx, "cdn-stat-minute", hex.EncodeToString(make([]byte, 32)), 1, bad)
	require.Error(t, e)
	require.NotContains(t, e.Error(), "TEST_ONLY_INVALID_INTEGER")
	denied, e := New(Config{URL: private.URL, CAFile: private.CAFile, Username: private.Username, Password: "TEST_ONLY_WRONG_PASSWORD"})
	require.NoError(t, e)
	t.Cleanup(denied.Close)
	require.Error(t, denied.Ensure(ctx))
	page, e = c.LatestPage(ctx, "cdn-stat-minute", probeNode, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), "")
	require.NoError(t, e)
	require.Len(t, page.Documents, 2)
	total := 0
	for _, raw := range page.Documents {
		var d struct{ Requests int }
		require.NoError(t, json.Unmarshal(raw, &d))
		total += d.Requests
	}
	require.Equal(t, 7, total)
	t.Log("Real ES: TLS, bounded role, strict mappings, revision retries, rollover identity and no-delete ILM passed")
}
