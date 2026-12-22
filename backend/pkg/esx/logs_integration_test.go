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

// M8-04, M8-05 against a real Elasticsearch: the lines that went in come back, to their owner only.
func TestLogsRealES(t *testing.T) {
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
	require.NoError(t, c.EnsureNodeLogStreams(ctx))

	from := time.Date(2003, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(rand.IntN(500_000)) * 10 * time.Minute)
	to := from.Add(10 * time.Minute)
	send := func(index string, docs []map[string]any) {
		var bulk strings.Builder
		for _, doc := range docs {
			body, err := json.Marshal(doc)
			require.NoError(t, err)
			fmt.Fprintf(&bulk, "{\"create\":{}}\n%s\n", body)
		}
		require.NoError(t, c.request(ctx, "POST", "/"+index+"/_bulk?refresh=true", ndjson(bulk.String()), nil))
	}
	at := func(offset time.Duration) string { return from.Add(offset).Format(time.RFC3339) }
	// Identifiers arrive as text, as the node writes them.
	web := func(i int, user string, extra map[string]any) map[string]any {
		doc := map[string]any{"@timestamp": at(time.Duration(i) * time.Second), "request_id": fmt.Sprintf("r%04d", i), "user_id": user, "site_id": user,
			"host": "a.example.test", "uri": fmt.Sprintf("/p/%d?q=1", i), "uri_path": fmt.Sprintf("/p/%d", i), "status": 200,
			"client_ip": "203.0.113.5", "bytes_sent": 10, "cache_status": "MISS", "layer": "L1", "req_headers": map[string]any{"accept": "*/*"}}
		for k, v := range extra {
			doc[k] = v
		}
		return doc
	}
	docs := []map[string]any{web(1, "2", map[string]any{"status": 404, "client_ip": "198.51.100.7", "cache_status": "HIT"}), web(2, "2", map[string]any{"layer": "L2"})}
	// More than one export batch.
	for i := 3; i < 2103; i++ {
		docs = append(docs, web(i%600, "1", map[string]any{"request_id": fmt.Sprintf("r%04d", i)}))
	}
	send("cdn-access", docs)

	base := LogQuery{Kind: LogAccess, AllUsers: true, From: from, To: to}
	rows, total, err := c.Logs(ctx, base, 0, 2)
	require.NoError(t, err)
	require.Equal(t, uint64(2101), total, "the second layer's copy is not listed")
	require.Len(t, rows, 2)

	// R-ES-01: the account sees its own line only, with the fields as they were written.
	own := base
	own.AllUsers, own.UserID = false, 2
	rows, total, err = c.Logs(ctx, own, 0, 10)
	require.NoError(t, err)
	require.Equal(t, uint64(1), total)
	require.Equal(t, "198.51.100.7", rows[0].Text("client_ip"))
	require.Equal(t, uint64(2), rows[0].Uint("user_id"))
	require.Equal(t, `{"accept":"*/*"}`, rows[0].Text("req_headers"))

	for name, q := range map[string]func(*LogQuery){
		"status": func(q *LogQuery) { q.Status = 404 }, "cache": func(q *LogQuery) { q.Cache = "hit" },
		"range": func(q *LogQuery) { q.ClientIP = "198.51.100.0/24" }, "uri": func(q *LogQuery) { q.URI = "/p/1?" },
		"address row": func(q *LogQuery) { q.Dimension, q.Value = RankIP, "198.51.100.*" },
		"url row":     func(q *LogQuery) { q.Dimension, q.Value = RankURL, "a.example.test/p/1" },
	} {
		narrowed := own
		q(&narrowed)
		_, total, err = c.Logs(ctx, narrowed, 0, 10)
		require.NoError(t, err, name)
		require.Equal(t, uint64(1), total, name)
	}

	seen := map[string]bool{}
	truncated, err := c.EachLog(ctx, base, 5000, func(l Line) error { seen[l.Text("request_id")] = true; return nil })
	require.NoError(t, err)
	require.False(t, truncated)
	require.Len(t, seen, 2101, "every line once")
	read := 0
	truncated, err = c.EachLog(ctx, base, 2050, func(Line) error { read++; return nil })
	require.NoError(t, err)
	require.True(t, truncated)
	require.Equal(t, 2050, read)

	hit := func(i int, user, action, attack, ip string) map[string]any {
		return map[string]any{"@timestamp": at(time.Duration(i) * time.Minute), "request_id": fmt.Sprintf("w%d", i), "user_id": user, "site_id": user,
			"host": "a.example.test", "uri": "/login", "client_ip": ip, "action": action, "attack_type": attack, "library_id": "3", "snippet": "x"}
	}
	send("cdn-waf", []map[string]any{hit(1, "1", "block", "sqli", "192.0.2.1"), hit(2, "1", "observe", "xss", "192.0.2.1"), hit(3, "1", "block", "sqli", "192.0.2.2"), hit(4, "2", "block", "sqli", "192.0.2.3")})
	mine := LogQuery{Kind: LogWAF, UserID: 1, From: from, To: to}
	summary, err := c.WAFSummary(ctx, mine, 5*time.Minute)
	require.NoError(t, err)
	require.Equal(t, [4]uint64{3, 2, 1, 2}, [4]uint64{summary.Total, summary.Blocked, summary.Observed, summary.ClientIPs})
	require.Equal(t, []WAFTypeCount{{"sqli", 2}, {"xss", 1}}, summary.Types)
	require.Equal(t, []WAFStep{{Time: from, Blocked: 2, Observed: 1}}, summary.Trend)
	mine.AttackType, mine.ClientIP = "sqli", "192.0.2.2"
	rows, total, err = c.Logs(ctx, mine, 0, 10)
	require.NoError(t, err)
	require.Equal(t, uint64(1), total)
	require.Equal(t, "w3", rows[0].Text("request_id"))

	send("cdn-stream-access", []map[string]any{{"@timestamp": at(time.Second), "user_id": "1", "stream_id": "4", "server_port": 3306, "client_ip": "192.0.2.9", "bytes_sent": 5, "bytes_received": 7, "protocol": "TCP"}})
	rows, total, err = c.Logs(ctx, LogQuery{Kind: LogStream, UserID: 1, From: from, To: to, Port: 3306}, 0, 10)
	require.NoError(t, err)
	require.Equal(t, uint64(1), total)
	require.Equal(t, float64(7), rows[0].Number("bytes_received"))
}
