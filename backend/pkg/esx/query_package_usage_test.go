package esx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestM509PackageUsageESOwnerScopeAndCompositeOrder(t *testing.T) {
	end := time.Date(2026, time.November, 12, 3, 5, 0, 0, time.UTC)
	start, minute := end.Add(-time.Hour), end.Add(-time.Minute)
	cursor := &PackageUsageCursor{MinuteMillis: minute.UnixMilli(), DocumentID: strings.Repeat("a", 64)}
	id := strings.Repeat("b", 64)
	type request struct {
		method, path, partial string
		body                  json.RawMessage
	}
	seen := make(chan request, 1)
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		seen <- request{method: r.Method, path: r.URL.Path, partial: r.URL.Query().Get("allow_partial_search_results"), body: raw}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"aggregations":{"current":{"after_key":{"minute":%d,"document_id":%q},"buckets":[{"latest":{"hits":{"hits":[{"_source":{"document_id":%q,"revision":2}}]}}}]}}}`, minute.UnixMilli(), id, id)
	})
	got, err := c.LatestPackageUsagePage(t.Context(), 17, 19, start, end, cursor)
	require.NoError(t, err)
	require.Equal(t, &PackageUsageCursor{MinuteMillis: minute.UnixMilli(), DocumentID: id}, got.After)
	require.Len(t, got.Documents, 1)
	require.JSONEq(t, fmt.Sprintf(`{"document_id":%q,"revision":2}`, id), string(got.Documents[0]))
	req := <-seen
	require.Equal(t, "POST", req.method)
	require.Equal(t, "/cdn-stat-minute/_search", req.path)
	require.Equal(t, "false", req.partial)
	require.JSONEq(t, fmt.Sprintf(`{
		"size":0,
		"query":{"bool":{"filter":[{"term":{"user_id":"17"}},{"term":{"user_package_id":"19"}},
			{"range":{"@timestamp":{"gte":%q,"lt":%q}}}]}},
		"aggs":{"current":{"composite":{"size":256,
			"after":{"minute":%d,"document_id":%q},
			"sources":[{"minute":{"date_histogram":{"field":"@timestamp","fixed_interval":"1m","order":"desc"}}},
				{"document_id":{"terms":{"field":"document_id"}}}]},
			"aggs":{"latest":{"top_hits":{"size":1,"sort":[{"revision":"desc"}],
				"_source":["@timestamp","document_id","revision","user_id","user_package_id","bytes_out","body_bytes_out"]}}}}}
	}`, start.Format(time.RFC3339), end.Format(time.RFC3339), cursor.MinuteMillis, cursor.DocumentID), string(req.body))
	_, err = c.LatestPackageUsagePage(t.Context(), 0, 19, start, end, nil)
	require.ErrorContains(t, err, "ES_QUERY_INVALID")
	_, err = c.LatestPackageUsagePage(t.Context(), 17, 19, start, end, &PackageUsageCursor{MinuteMillis: minute.UnixMilli() + 1, DocumentID: id})
	require.ErrorContains(t, err, "ES_QUERY_INVALID")
}
