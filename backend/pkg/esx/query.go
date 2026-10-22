package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type Page struct {
	Documents []json.RawMessage
	After     string
}

// LatestPage selects the highest committed PG revision for each logical row.
// It exposes a closed composite cursor; M3-11/M8 must paginate these current rows
// before range aggregation. A raw sum over immutable ES revisions is incorrect.
func (c *Client) LatestPage(ctx context.Context, stream, node string, start, end time.Time, after string) (Page, error) {
	var page Page
	if !validStream(stream) || node == "" || len(node) > 128 || !start.Before(end) || (after != "" && len(after) != 64) || strings.Trim(after, "0123456789abcdef") != "" {
		return page, fmt.Errorf("ES_QUERY_INVALID")
	}
	composite := map[string]any{"size": 256, "sources": []any{map[string]any{"document_id": map[string]any{"terms": map[string]any{"field": "document_id"}}}}}
	if after != "" {
		composite["after"] = map[string]any{"document_id": after}
	}
	body := map[string]any{"size": 0, "query": map[string]any{"bool": map[string]any{"filter": []any{map[string]any{"term": map[string]any{"node_id": node}}, map[string]any{"range": map[string]any{"@timestamp": map[string]any{"gte": start.UTC().Format(time.RFC3339Nano), "lt": end.UTC().Format(time.RFC3339Nano)}}}}}}, "aggs": map[string]any{"current": map[string]any{"composite": composite, "aggs": map[string]any{"latest": map[string]any{"top_hits": map[string]any{"size": 1, "sort": []any{map[string]any{"revision": "desc"}}}}}}}}
	var response struct {
		TimedOut bool `json:"timed_out"`
		Shards   struct {
			Failed int `json:"failed"`
		} `json:"_shards"`
		Aggregations struct {
			Current struct {
				After   map[string]string `json:"after_key"`
				Buckets []struct {
					Latest struct {
						Hits struct {
							Hits []struct {
								Source json.RawMessage `json:"_source"`
							} `json:"hits"`
						} `json:"hits"`
					} `json:"latest"`
				} `json:"buckets"`
			} `json:"current"`
		} `json:"aggregations"`
	}
	if e := c.request(ctx, "POST", "/"+stream+"/_search?allow_partial_search_results=false", body, &response); e != nil {
		return page, e
	}
	if response.TimedOut || response.Shards.Failed > 0 || response.Aggregations.Current.Buckets == nil {
		return page, fmt.Errorf("ES_QUERY_INCOMPLETE")
	}
	for _, bucket := range response.Aggregations.Current.Buckets {
		if len(bucket.Latest.Hits.Hits) != 1 || len(bucket.Latest.Hits.Hits[0].Source) == 0 {
			return Page{}, fmt.Errorf("ES_QUERY_RESPONSE_INVALID")
		}
		page.Documents = append(page.Documents, bucket.Latest.Hits.Hits[0].Source)
	}
	if len(response.Aggregations.Current.Buckets) > 0 {
		page.After = response.Aggregations.Current.After["document_id"]
	}
	return page, nil
}
