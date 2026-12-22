package esx

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// M8-04: the conditions of a log search.
func TestLogFilters(t *testing.T) {
	from := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	q := LogQuery{Kind: LogAccess, UserID: 7, From: from, To: from.Add(time.Hour)}
	text := func(q LogQuery) string {
		filters, err := logFilters(q)
		require.NoError(t, err)
		raw, err := json.Marshal(filters)
		require.NoError(t, err)
		return string(raw)
	}

	// R-ES-01: one account or the whole platform, never neither or both.
	require.Contains(t, text(q), `{"term":{"user_id":7}}`)
	for _, bad := range []LogQuery{{Kind: LogAccess, From: q.From, To: q.To}, {Kind: LogWAF, UserID: 7, AllUsers: true, From: q.From, To: q.To}, {Kind: "OTHER", AllUsers: true, From: q.From, To: q.To}} {
		_, err := logFilters(bad)
		require.Error(t, err)
	}

	q.ClientIP = "not an address"
	_, err := logFilters(q)
	require.ErrorIs(t, err, errNothingMatches)

	// R-STAT-05: an address row of a ranking has its last part hidden; its logs are that range.
	q.ClientIP, q.Dimension, q.Value = "", RankIP, "203.0.113.*"
	require.Contains(t, text(q), `{"term":{"client_ip":"203.0.113.0/24"}}`)
	q.Dimension, q.Value = RankURL, "a.example.test/x/y"
	require.Contains(t, text(q), `{"term":{"uri_path":"/x/y"}}`)
	q.Dimension, q.Value = "NO_SUCH", "x"
	_, err = logFilters(q)
	require.Error(t, err)
}

func TestLineValues(t *testing.T) {
	line := Line{"status": float64(404), "site_id": "12", "node_id": "", "req_headers": map[string]any{"a": "b"}}
	require.Equal(t, "404", line.Text("status"))
	require.Equal(t, uint64(12), line.Uint("site_id"))
	require.Zero(t, line.Uint("node_id"))
	require.Equal(t, `{"a":"b"}`, line.Text("req_headers"))
	require.Empty(t, line.Text("missing"))
}
