package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type Page struct {
	Documents []json.RawMessage
	After     string
}

func validDocumentID(id string) bool {
	return len(id) == 64 && strings.Trim(id, "0123456789abcdef") == ""
}

// LatestPage selects the highest committed PG revision for each logical row.
// It exposes a closed composite cursor; M3-11/M8 must paginate these current rows
// before range aggregation. A raw sum over immutable ES revisions is incorrect.
func (c *Client) LatestPage(ctx context.Context, stream, node string, start, end time.Time, after string) (Page, error) {
	if !validStream(stream) || node == "" || len(node) > 128 || !start.Before(end) || (after != "" && !validDocumentID(after)) {
		return Page{}, fmt.Errorf("ES_QUERY_INVALID")
	}
	composite := revisionComposite(nil)
	if after != "" {
		composite["after"] = map[string]any{"document_id": after}
	}
	filters := []any{map[string]any{"term": map[string]any{"node_id": node}}}
	documents, next, err := c.latestDocuments(ctx, stream, start, end, composite, filters, nil)
	if err != nil {
		return Page{}, err
	}
	var id string
	if raw, ok := next["document_id"]; ok && (json.Unmarshal(raw, &id) != nil || !validDocumentID(id)) {
		return Page{}, fmt.Errorf("ES_QUERY_RESPONSE_INVALID")
	}
	return Page{Documents: documents, After: id}, nil
}

// PackageUsageCursor is internal to the master; minute keys use ES epoch milliseconds.
type PackageUsageCursor struct {
	MinuteMillis int64
	DocumentID   string
}

type PackageUsagePage struct {
	Documents []json.RawMessage
	After     *PackageUsageCursor
}

func validPackageUsageCursor(cursor *PackageUsageCursor, start, end time.Time) bool {
	minute := time.UnixMilli(cursor.MinuteMillis)
	return validDocumentID(cursor.DocumentID) && !minute.Before(start) && minute.Before(end) && minute.Equal(minute.Truncate(time.Minute))
}

// LatestPackageUsagePage requires both the occurrence owner and package. A
// logical row has one immutable UTC minute, so composite ordering by minute
// and ID permits bounded chart pages without scanning the older range.
// R-ES-01 / U-077：套餐图表按发生时归属过滤后读取每条逻辑记录的最新修订。
func (c *Client) LatestPackageUsagePage(ctx context.Context, owner, packageID uint64, start, end time.Time, after *PackageUsageCursor) (PackageUsagePage, error) {
	if owner == 0 || owner > math.MaxInt64 || packageID == 0 || packageID > math.MaxInt64 ||
		!start.Before(end) || (after != nil && !validPackageUsageCursor(after, start, end)) {
		return PackageUsagePage{}, fmt.Errorf("ES_QUERY_INVALID")
	}
	composite := revisionComposite([]any{
		map[string]any{"minute": map[string]any{"date_histogram": map[string]any{
			"field": "@timestamp", "fixed_interval": "1m", "order": "desc",
		}}},
	})
	if after != nil {
		composite["after"] = map[string]any{"minute": after.MinuteMillis, "document_id": after.DocumentID}
	}
	filters := []any{
		map[string]any{"term": map[string]any{"user_id": strconv.FormatUint(owner, 10)}},
		map[string]any{"term": map[string]any{"user_package_id": strconv.FormatUint(packageID, 10)}},
	}
	fields := []string{"@timestamp", "document_id", "revision", "user_id", "user_package_id", "bytes_out", "body_bytes_out"}
	documents, next, err := c.latestDocuments(ctx, "cdn-stat-minute", start, end, composite, filters, fields)
	if err != nil {
		return PackageUsagePage{}, err
	}
	page := PackageUsagePage{Documents: documents}
	if len(next) > 0 {
		cursor := new(PackageUsageCursor)
		if json.Unmarshal(next["minute"], &cursor.MinuteMillis) != nil ||
			json.Unmarshal(next["document_id"], &cursor.DocumentID) != nil ||
			!validPackageUsageCursor(cursor, start, end) {
			return PackageUsagePage{}, fmt.Errorf("ES_QUERY_RESPONSE_INVALID")
		}
		page.After = cursor
	}
	return page, nil
}

func revisionComposite(sources []any) map[string]any {
	return map[string]any{
		"size": 256,
		"sources": append(sources,
			map[string]any{"document_id": map[string]any{"terms": map[string]any{"field": "document_id"}}}),
	}
}

func (c *Client) latestDocuments(ctx context.Context, stream string, start, end time.Time, composite map[string]any, filters []any, fields []string) ([]json.RawMessage, map[string]json.RawMessage, error) {
	filters = append(filters, map[string]any{"range": map[string]any{
		"@timestamp": map[string]any{"gte": start.UTC().Format(time.RFC3339Nano), "lt": end.UTC().Format(time.RFC3339Nano)},
	}})
	topHits := map[string]any{"size": 1, "sort": []any{map[string]any{"revision": "desc"}}}
	if len(fields) > 0 {
		topHits["_source"] = fields
	}
	body := map[string]any{
		"size":  0,
		"query": map[string]any{"bool": map[string]any{"filter": filters}},
		"aggs": map[string]any{"current": map[string]any{
			"composite": composite,
			"aggs":      map[string]any{"latest": map[string]any{"top_hits": topHits}},
		}},
	}
	var response struct {
		TimedOut bool `json:"timed_out"`
		Shards   struct {
			Failed int `json:"failed"`
		} `json:"_shards"`
		Aggregations struct {
			Current struct {
				After   map[string]json.RawMessage `json:"after_key"`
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
	if err := c.request(ctx, "POST", "/"+stream+"/_search?allow_partial_search_results=false", body, &response); err != nil {
		return nil, nil, err
	}
	current := response.Aggregations.Current
	if response.TimedOut || response.Shards.Failed > 0 || current.Buckets == nil {
		return nil, nil, fmt.Errorf("ES_QUERY_INCOMPLETE")
	}
	if len(current.Buckets) == 0 {
		return nil, nil, nil
	}
	documents := make([]json.RawMessage, 0, len(current.Buckets))
	for _, bucket := range current.Buckets {
		hits := bucket.Latest.Hits.Hits
		if len(hits) != 1 || len(hits[0].Source) == 0 {
			return nil, nil, fmt.Errorf("ES_QUERY_RESPONSE_INVALID")
		}
		documents = append(documents, hits[0].Source)
	}
	return documents, current.After, nil
}
