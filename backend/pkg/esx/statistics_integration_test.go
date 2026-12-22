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

// M8-02..04 against a real Elasticsearch: known records in, the same figures out.
func TestStatisticsRealES(t *testing.T) {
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

	from := time.Date(2002, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(rand.IntN(500_000)) * 10 * time.Minute)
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
	web := func(offset time.Duration, user int, extra map[string]any) map[string]any {
		doc := map[string]any{"@timestamp": at(offset), "user_id": user, "site_id": user * 11, "host": "a.example.test",
			"uri_path": "/x", "server_port": 443, "client_ip": "203.0.113.5", "bytes_sent": 600, "status": 200,
			"cache_status": "MISS", "layer": "L1", "country": "CN", "province": "浙江省", "isp": "电信",
			"tls_fingerprint": "", "http_fingerprint": "hf1", "user_agent": "curl", "referer": ""}
		for k, v := range extra {
			doc[k] = v
		}
		return doc
	}
	send("cdn-access", []map[string]any{
		web(10*time.Second, 1, map[string]any{"origin_time": 0.2, "origin_bytes": 100, "upstream_bytes_received": "100"}),
		web(20*time.Second, 1, map[string]any{"cache_status": "HIT", "bytes_sent": 900, "request_time": 0.5, "upstream_status": "502, 200"}),
		web(70*time.Second, 1, map[string]any{"status": 404, "referer": "https://ref.example.test/*?", "tls_fingerprint": "abc"}),
		web(80*time.Second, 2, map[string]any{"status": 502, "host": "b.example.test", "server_port": 80, "origin_time": 0.4, "origin_bytes": 50, "upstream_status": "200, 502", "request_time": 1.5}),
		web(90*time.Second, 1, map[string]any{"layer": "L2"}),
	})

	all := SeriesQuery{AllUsers: true, From: from, To: to, Step: 5 * time.Minute}
	series, err := c.TrafficSeries(ctx, all)
	require.NoError(t, err)
	require.Equal(t, from.Add(80*time.Second), series.Latest)
	require.Len(t, series.Buckets, 1)
	b := series.Buckets[0]
	require.Equal(t, uint64(4), b.Requests, "the second layer's copy is not counted")
	require.Equal(t, uint64(2700), b.Bytes)
	require.Equal(t, uint64(1500), b.PeakMinuteBytes, "the busiest minute: 600 + 900")
	require.Equal(t, [4]uint64{1, 900, 1, 1}, [4]uint64{b.Hits, b.HitBytes, b.Status4xx, b.Status5xx})
	require.Equal(t, [3]uint64{150, 100, 2}, [3]uint64{b.OriginBytes, b.PeakMinuteOriginBytes, b.OriginRequests})
	require.InDelta(t, 0.6, b.OriginSeconds, 1e-9)
	require.Equal(t, [4]uint64{2, 0, 0, 1}, [4]uint64{b.Status2xx, b.Status3xx, b.OriginStatus4xx, b.OriginStatus5xx}, "only the last origin attempt counts")
	require.InDelta(t, 2.0, b.ResponseSeconds, 1e-9)

	// R-ES-01: user 2 sees only its own request; host and port narrow the view.
	mine := all
	mine.AllUsers, mine.UserID = false, 2
	series, err = c.TrafficSeries(ctx, mine)
	require.NoError(t, err)
	require.Equal(t, uint64(1), series.Buckets[0].Requests)
	byHost := all
	byHost.Host, byHost.Port = "a.example.test", 443
	series, err = c.TrafficSeries(ctx, byHost)
	require.NoError(t, err)
	require.Equal(t, uint64(3), series.Buckets[0].Requests)

	rank := func(dimension, keyword string) []RankingRow {
		rows, err := c.Ranking(ctx, RankingQuery{AllUsers: true, From: from, To: to, Dimension: dimension, Size: 10, Keyword: keyword})
		require.NoError(t, err)
		return rows
	}
	require.Equal(t, []RankingRow{{Key: "abc", UserID: 1, Requests: 1, Bytes: 600}}, rank(RankTLSFingerprint, ""), "requests without TLS are left out")
	require.Equal(t, []RankingRow{{Key: "https://ref.example.test/*?", UserID: 1, Requests: 1, Bytes: 600}}, rank(RankReferer, "test/*?"), "wildcard characters are literal")
	require.Empty(t, rank(RankReferer, "test/?*"))
	require.Len(t, rank(RankHTTPFingerprint, ""), 2)
	require.Len(t, rank(RankProvince, "浙江"), 2)
	require.Len(t, rank(RankDomain, "B.EXAMPLE"), 1)
	require.Len(t, rank(RankURL, "/x"), 2)
	byAddress := rank(RankIP, "203.0.113.0/24")
	require.Len(t, byAddress, 2, "the same address under two accounts stays two rows")
	require.Equal(t, uint64(150), byAddress[0].OriginBytes+byAddress[1].OriginBytes)
	require.Empty(t, rank(RankIP, "not-an-address"))
	require.Len(t, rank(RankISP, ""), 2)
	require.Len(t, rank(RankUserAgent, ""), 2)

	stream := func(offset time.Duration, user, port int, ip string, out, in int) map[string]any {
		return map[string]any{"@timestamp": at(offset), "user_id": user, "stream_id": 3, "protocol": "TCP", "server_port": port,
			"client_ip": ip, "bytes_sent": out, "bytes_received": in, "country": "JP", "province": "Tokyo", "city": "未知", "isp": "未知", "layer": "L1"}
	}
	send("cdn-stream-access", []map[string]any{
		stream(5*time.Second, 1, 9000, "203.0.113.5", 100, 10), stream(65*time.Second, 1, 9000, "203.0.113.6", 300, 30),
		stream(70*time.Second, 2, 9100, "203.0.113.5", 50, 5),
	})
	ports, err := c.PortSeries(ctx, all)
	require.NoError(t, err)
	p := ports.Buckets[0]
	require.Equal(t, [4]uint64{3, 450, 45, 350}, [4]uint64{p.Requests, p.Bytes, p.BytesIn, p.PeakMinuteBytes})
	portRank := func(dimension string, user uint64) []PortRankingRow {
		rows, err := c.PortRanking(ctx, PortRankingQuery{UserID: user, AllUsers: user == 0, From: from, To: to, Dimension: dimension, Size: 10})
		require.NoError(t, err)
		return rows
	}
	require.Equal(t, []PortRankingRow{{Port: 9000, Protocol: "TCP", UserID: 1, Connections: 2, BytesOut: 400, BytesIn: 40}}, portRank(RankPort, 1))
	require.Equal(t, []PortRankingRow{{Key: "JP", UserID: 2, Connections: 1, BytesOut: 50, BytesIn: 5}}, portRank(RankCountry, 2))
	require.Len(t, portRank(RankIP, 0), 3)
	require.Len(t, portRank(RankCity, 0), 2)
}
