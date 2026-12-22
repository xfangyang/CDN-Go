package esx

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// R-ES-01: every statistics search needs exactly one of "all users" and one user, and the user
// filter is in the search itself.
func TestStatisticsSearchesCarryTheScope(t *testing.T) {
	from := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	builders := map[string]func(user uint64, all bool) (map[string]any, error){
		"series": func(u uint64, a bool) (map[string]any, error) {
			return seriesBody(SeriesQuery{UserID: u, AllUsers: a, From: from, To: to, Step: time.Minute}, false)
		},
		"ports": func(u uint64, a bool) (map[string]any, error) {
			return seriesBody(SeriesQuery{UserID: u, AllUsers: a, From: from, To: to, Step: time.Minute}, true)
		},
		"ranking": func(u uint64, a bool) (map[string]any, error) {
			return rankingBody(RankingQuery{UserID: u, AllUsers: a, From: from, To: to, Dimension: RankDomain, Size: 10, Keyword: "x"})
		},
		"port ranking": func(u uint64, a bool) (map[string]any, error) {
			return portRankingBody(PortRankingQuery{UserID: u, AllUsers: a, From: from, To: to, Dimension: RankPort, Size: 10})
		},
	}
	for name, build := range builders {
		for _, bad := range []struct {
			user uint64
			all  bool
		}{{0, false}, {7, true}} {
			_, err := build(bad.user, bad.all)
			require.Error(t, err, name)
		}
		body, err := build(7, false)
		require.NoError(t, err, name)
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		require.Contains(t, string(raw), `{"term":{"user_id":7}}`, name)
		body, err = build(0, true)
		require.NoError(t, err, name)
		raw, err = json.Marshal(body)
		require.NoError(t, err)
		require.NotContains(t, string(raw), `"term":{"user_id"`, name)
	}
}
