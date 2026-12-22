//go:build integration && es_local

package esx

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// M8-01 against a real Elasticsearch: a data stream created by the previous version takes the
// new fields, and the retention settings decide each stream's lifecycle and can be cleared again.
func TestRetentionRealES(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("CDN_ES_TEST_CONFIG"))
	require.NoError(t, err, "CDN_ES_TEST_CONFIG required")
	var private struct {
		URL, Username  string
		CAFile         string `json:"ca_file"`
		MasterPassword string `json:"master_password"`
	}
	require.NoError(t, json.Unmarshal(raw, &private))
	c, err := New(Config{URL: private.URL, CAFile: private.CAFile, Username: private.Username, Password: private.MasterPassword})
	require.NoError(t, err)
	t.Cleanup(c.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	require.NoError(t, c.Ensure(ctx))
	_, err = c.MonitorResultWriteIndex(ctx)
	require.NoError(t, err)
	require.NoError(t, c.EnsureNodeLogStreams(ctx))

	// Put the template of the previous version back and let the next run upgrade it.
	old := NodeLogTemplate("cdn-access")
	old["_meta"] = map[string]any{"cdn_go_schema_version": 1}
	properties := old["template"].(map[string]any)["mappings"].(map[string]any)["properties"].(map[string]any)
	for name := range nodeLogFieldsV2() {
		delete(properties, name)
	}
	require.NoError(t, c.request(ctx, "PUT", "/_index_template/cdn-access-m3-v1", old, nil))
	require.NoError(t, c.EnsureNodeLogStreams(ctx))
	require.NoError(t, c.request(ctx, "POST", "/cdn-access/_doc?refresh=true", map[string]any{
		"@timestamp":  time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
		"origin_time": 0.25, "origin_bytes": 10, "layer": "L1", "http_fingerprint": "TEST_ONLY"}, nil))

	lifecycle := func(stream string) string {
		var data struct {
			Streams []struct {
				Indices []struct {
					Name string `json:"index_name"`
				} `json:"indices"`
			} `json:"data_streams"`
		}
		require.NoError(t, c.request(ctx, "GET", "/_data_stream/"+stream, nil, &data))
		name := data.Streams[0].Indices[len(data.Streams[0].Indices)-1].Name
		var settings map[string]struct {
			Settings map[string]any `json:"settings"`
		}
		require.NoError(t, c.request(ctx, "GET", "/"+name+"/_settings?flat_settings=true", nil, &settings))
		return setting(settings[name].Settings, "index.lifecycle.name")
	}
	deleteAge := func(name string) string {
		var out map[string]struct {
			Policy struct {
				Phases map[string]struct {
					MinAge string `json:"min_age"`
				} `json:"phases"`
			} `json:"policy"`
		}
		require.NoError(t, c.request(ctx, "GET", "/_ilm/policy/"+name, nil, &out))
		return out[name].Policy.Phases["delete"].MinAge
	}
	days := Retention{AccessLogDays: 7, WAFLogDays: 30, NodeMonitorDays: 30, MinuteStatsDays: 90}
	require.NoError(t, c.SyncRetention(ctx, days))
	require.NoError(t, c.SyncRetention(ctx, days), "a second pass changes nothing")
	for stream, want := range map[string]string{
		"cdn-access": "cdn-go-retention-access-v1", "cdn-stream-access": "cdn-go-retention-access-v1",
		"cdn-waf": "cdn-go-retention-waf-v1", "cdn-node-metric": "cdn-go-retention-monitor-v1",
		"cdn-monitor-result": "cdn-go-retention-monitor-v1", "cdn-stat-minute": "cdn-go-retention-stat-v1",
	} {
		require.Equal(t, want, lifecycle(stream), stream)
	}
	require.Equal(t, "7d", deleteAge("cdn-go-retention-access-v1"))
	require.Equal(t, "90d", deleteAge("cdn-go-retention-stat-v1"))
	// The writers accept the streams as they are now.
	require.NoError(t, c.EnsureNodeLogStreams(ctx))
	_, err = c.MonitorResultWriteIndex(ctx)
	require.NoError(t, err)

	// Clearing the settings keeps everything again.
	require.NoError(t, c.SyncRetention(ctx, Retention{}))
	require.Equal(t, "", deleteAge("cdn-go-retention-access-v1"), "a cleared setting removes the delete phase")
	require.Equal(t, "cdn-go-retention-access-v1", lifecycle("cdn-access"))
}
