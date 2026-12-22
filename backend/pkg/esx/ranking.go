package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// M8-06 / §9.1, §11.3: rankings over the access logs.

// Ranking dimensions.
const (
	RankDomain  = "DOMAIN"
	RankURL     = "URL"
	RankIP      = "IP"
	RankCountry = "COUNTRY"
)

// UnknownRegion is what the node writes for a place it cannot tell. / R-STAT-06
const UnknownRegion = "未知"

// RankingQuery asks for the most requested objects in [From, To). Either AllUsers is set
// (the platform view) or UserID names the one account whose logs may be read. / R-ES-01
type RankingQuery struct {
	UserID    uint64
	AllUsers  bool
	From, To  time.Time
	Dimension string
	Size      int
}

// RankingRow is one ranked object. For RankDomain a row without Key holds the requests no site
// matched on Port. UserID is the owner, zero when unmatched. / R-STAT-02
type RankingRow struct {
	Key      string
	Port     uint32
	UserID   uint64
	Requests uint64
	Bytes    uint64
}

// rankingBody builds the search; it is the only place the user filter is written. / R-ES-01
func rankingBody(q RankingQuery) (map[string]any, error) {
	if q.AllUsers == (q.UserID != 0) {
		return nil, fmt.Errorf("ES_SCOPE_INVALID")
	}
	if !q.From.Before(q.To) || q.Size <= 0 || q.Size > 100 {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters := []any{map[string]any{"range": map[string]any{"@timestamp": map[string]any{
		"gte": q.From.UTC().Format(time.RFC3339), "lt": q.To.UTC().Format(time.RFC3339)}}}}
	if !q.AllUsers {
		filters = append(filters, map[string]any{"term": map[string]any{"user_id": q.UserID}})
	}
	// Ranked by owner and object, so the same name under two accounts stays two rows. / R-STAT-02
	terms := []any{map[string]any{"field": "user_id", "missing": 0}}
	switch q.Dimension {
	case RankDomain:
		terms = append(terms, map[string]any{"field": "host"})
	case RankURL:
		terms = append(terms, map[string]any{"field": "host"}, map[string]any{"field": "uri_path"})
	case RankIP:
		terms = append(terms, map[string]any{"field": "client_ip"})
	case RankCountry:
		terms = append(terms, map[string]any{"field": "country", "missing": UnknownRegion})
	default:
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	traffic := map[string]any{"bytes": map[string]any{"sum": map[string]any{"field": "bytes_sent"}}}
	top := map[string]any{"multi_terms": map[string]any{"terms": terms, "size": q.Size}, "aggs": traffic}
	aggs := map[string]any{"ranked": map[string]any{"filter": map[string]any{"match_all": map[string]any{}}, "aggs": map[string]any{"top": top}}}
	if q.Dimension == RankDomain {
		// Requests no site matched are one row per port, not one per made-up Host header.
		matched := map[string]any{"exists": map[string]any{"field": "site_id"}}
		aggs["ranked"].(map[string]any)["filter"] = matched
		if q.AllUsers {
			aggs["unmatched"] = map[string]any{
				"filter": map[string]any{"bool": map[string]any{"must_not": matched}},
				"aggs":   map[string]any{"top": map[string]any{"terms": map[string]any{"field": "server_port", "size": q.Size}, "aggs": traffic}},
			}
		}
	}
	return map[string]any{"size": 0, "query": map[string]any{"bool": map[string]any{"filter": filters}}, "aggs": aggs}, nil
}

type rankingBucket struct {
	Key   json.RawMessage `json:"key"`
	Count uint64          `json:"doc_count"`
	Bytes struct {
		Value float64 `json:"value"`
	} `json:"bytes"`
}

type rankingResult struct {
	Aggregations map[string]struct {
		Top struct {
			Buckets []rankingBucket `json:"buckets"`
		} `json:"top"`
	} `json:"aggregations"`
}

// Ranking returns the ranked rows, unordered beyond the store's own request-count order.
// A missing log stream means no logs yet, not a failure.
func (c *Client) Ranking(ctx context.Context, q RankingQuery) ([]RankingRow, error) {
	body, err := rankingBody(q)
	if err != nil {
		return nil, err
	}
	var result rankingResult
	err = c.request(ctx, "POST", "/cdn-access/_search?ignore_unavailable=true&allow_no_indices=true&filter_path=aggregations", body, &result)
	if status(err, 404) {
		return []RankingRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	return rankingRows(q.Dimension, result)
}

func rankingRows(dimension string, result rankingResult) ([]RankingRow, error) {
	rows := []RankingRow{}
	for _, bucket := range result.Aggregations["ranked"].Top.Buckets {
		var key []any
		if err := json.Unmarshal(bucket.Key, &key); err != nil || len(key) < 2 {
			return nil, fmt.Errorf("ES_RESPONSE_INVALID")
		}
		owner, err := strconv.ParseUint(rankingText(key[0]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ES_RESPONSE_INVALID")
		}
		name := rankingText(key[1])
		if dimension == RankURL {
			if len(key) < 3 {
				return nil, fmt.Errorf("ES_RESPONSE_INVALID")
			}
			name += rankingText(key[2])
		}
		rows = append(rows, RankingRow{Key: name, UserID: owner, Requests: bucket.Count, Bytes: uint64(bucket.Bytes.Value)})
	}
	for _, bucket := range result.Aggregations["unmatched"].Top.Buckets {
		var port uint32
		if err := json.Unmarshal(bucket.Key, &port); err != nil {
			return nil, fmt.Errorf("ES_RESPONSE_INVALID")
		}
		rows = append(rows, RankingRow{Port: port, Requests: bucket.Count, Bytes: uint64(bucket.Bytes.Value)})
	}
	return rows, nil
}

func rankingText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatUint(uint64(v), 10)
	default:
		return ""
	}
}

// Health reports the cluster colour: green, yellow or red.
func (c *Client) Health(ctx context.Context) (string, error) {
	var result struct {
		Status string `json:"status"`
	}
	if err := c.request(ctx, "GET", "/_cluster/health?filter_path=status", nil, &result); err != nil {
		return "", err
	}
	return result.Status, nil
}
