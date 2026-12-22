package esx

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// R-ES-01: a query names one user or explicitly all of them, never neither.
func TestRankingBodyAlwaysScoped(t *testing.T) {
	from := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	query := RankingQuery{UserID: 42, From: from, To: from.Add(30 * time.Minute), Dimension: RankDomain, Size: 10}
	body, err := rankingBody(query)
	require.NoError(t, err)
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	require.Contains(t, string(raw), `{"term":{"user_id":42}}`)
	require.NotContains(t, string(raw), "unmatched", "requests no site matched belong to nobody")

	for _, bad := range []RankingQuery{
		{From: query.From, To: query.To, Dimension: RankDomain, Size: 10},
		{UserID: 1, AllUsers: true, From: query.From, To: query.To, Dimension: RankDomain, Size: 10},
		{UserID: 1, From: query.To, To: query.From, Dimension: RankDomain, Size: 10},
		{UserID: 1, From: query.From, To: query.To, Dimension: "COOKIE", Size: 10},
		{UserID: 1, From: query.From, To: query.To, Dimension: RankIP},
	} {
		_, err = rankingBody(bad)
		require.Error(t, err)
	}
}

func TestRankingRows(t *testing.T) {
	var result rankingResult
	require.NoError(t, json.Unmarshal([]byte(`{"aggregations":{
		"ranked":{"top":{"buckets":[{"key":[2,"a.example.test","/x"],"doc_count":3,"bytes":{"value":900}}]}},
		"unmatched":{"top":{"buckets":[]}}}}`), &result))
	rows, err := rankingRows(RankURL, result)
	require.NoError(t, err)
	require.Equal(t, []RankingRow{{Key: "a.example.test/x", UserID: 2, Requests: 3, Bytes: 900}}, rows)

	require.NoError(t, json.Unmarshal([]byte(`{"aggregations":{
		"ranked":{"top":{"buckets":[]}},
		"unmatched":{"top":{"buckets":[{"key":80,"doc_count":4,"bytes":{"value":100}}]}}}}`), &result))
	rows, err = rankingRows(RankDomain, result)
	require.NoError(t, err)
	require.Equal(t, []RankingRow{{Port: 80, Requests: 4, Bytes: 100}}, rows)
}
