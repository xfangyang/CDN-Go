//go:build integration && es_local

package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Rankings against a real Elasticsearch with a test-only account. CDN_ES_TEST_CONFIG
// names a file holding url, username, ca_file and master_password.
func TestRankingRealES(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	require.NoError(t, c.EnsureNodeLogStreams(ctx))
	health, err := c.Health(ctx)
	require.NoError(t, err)
	require.Contains(t, []string{"green", "yellow"}, health)

	// A window of its own per run, so earlier runs do not add to the counts.
	from := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(rand.IntN(5_000_000)) * time.Minute)
	var bulk strings.Builder
	add := func(user, site int, host, path, ip, country string, bytes int) {
		doc := map[string]any{"@timestamp": from.Add(10 * time.Second).Format(time.RFC3339), "host": host, "uri_path": path, "client_ip": ip, "bytes_sent": bytes, "server_port": 80}
		if site != 0 {
			doc["user_id"], doc["site_id"] = user, site
		}
		if country != "" {
			doc["country"] = country
		}
		body, err := json.Marshal(doc)
		require.NoError(t, err)
		fmt.Fprintf(&bulk, "{\"create\":{}}\n%s\n", body)
	}
	add(1, 11, "one.example.test", "/a", "203.0.113.5", "中国", 100)
	add(1, 11, "one.example.test", "/a", "203.0.113.5", "中国", 100)
	add(2, 22, "two.example.test", "/b", "198.51.100.7", "", 700)
	add(0, 0, "192.0.2.1", "/", "198.51.100.9", "", 50)
	require.NoError(t, c.request(ctx, "POST", "/cdn-access/_bulk?refresh=true", ndjson(bulk.String()), nil))

	ask := func(dimension string, user uint64) []RankingRow {
		rows, err := c.Ranking(ctx, RankingQuery{UserID: user, AllUsers: user == 0, From: from, To: from.Add(time.Minute), Dimension: dimension, Size: 10})
		require.NoError(t, err)
		return rows
	}
	require.ElementsMatch(t, []RankingRow{
		{Key: "one.example.test", UserID: 1, Requests: 2, Bytes: 200},
		{Key: "two.example.test", UserID: 2, Requests: 1, Bytes: 700},
		{Port: 80, Requests: 1, Bytes: 50},
	}, ask(RankDomain, 0))
	// R-ES-01: user 1 sees nothing of user 2 or of unmatched requests.
	require.Equal(t, []RankingRow{{Key: "one.example.test", UserID: 1, Requests: 2, Bytes: 200}}, ask(RankDomain, 1))
	require.Equal(t, []RankingRow{{Key: "two.example.test/b", UserID: 2, Requests: 1, Bytes: 700}}, ask(RankURL, 2))
	require.Equal(t, []RankingRow{{Key: "203.0.113.5", UserID: 1, Requests: 2, Bytes: 200}}, ask(RankIP, 1))
	// R-STAT-06: a place nobody recorded is unknown, not guessed.
	require.Equal(t, []RankingRow{{Key: UnknownRegion, UserID: 2, Requests: 1, Bytes: 700}}, ask(RankCountry, 2))
}
