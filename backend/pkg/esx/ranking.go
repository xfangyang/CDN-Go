package esx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// M8-06 / §9.1, §11.3: rankings over the access logs.

// Ranking dimensions. / §9.17
const (
	RankDomain          = "DOMAIN"
	RankURL             = "URL"
	RankIP              = "IP"
	RankCountry         = "COUNTRY"
	RankProvince        = "PROVINCE"
	RankISP             = "ISP"
	RankTLSFingerprint  = "TLS_FINGERPRINT"
	RankHTTPFingerprint = "HTTP_FINGERPRINT"
	RankUserAgent       = "USER_AGENT"
	RankReferer         = "REFERER"
)

// rankedFields are the log fields a dimension is grouped by. An empty value means the request
// had none (no TLS, no Referer) and is left out; regions say 未知 instead. / R-STAT-06
var rankedFields = map[string]struct {
	fields        []string
	skipEmpty     bool
	unknownRegion bool
}{
	RankDomain:          {fields: []string{"host"}},
	RankURL:             {fields: []string{"host", "uri_path"}},
	RankIP:              {fields: []string{"client_ip"}},
	RankCountry:         {fields: []string{"country"}, unknownRegion: true},
	RankProvince:        {fields: []string{"province"}, unknownRegion: true},
	RankISP:             {fields: []string{"isp"}, unknownRegion: true},
	RankTLSFingerprint:  {fields: []string{"tls_fingerprint"}, skipEmpty: true},
	RankHTTPFingerprint: {fields: []string{"http_fingerprint"}, skipEmpty: true},
	RankUserAgent:       {fields: []string{"user_agent"}, skipEmpty: true},
	RankReferer:         {fields: []string{"referer"}, skipEmpty: true},
}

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
	// Keyword narrows the ranked objects before they are counted. / R-STAT-04
	Keyword string
}

// RankingRow is one ranked object. For RankDomain a row without Key holds the requests no site
// matched on Port. UserID is the owner, zero when unmatched. / R-STAT-02
type RankingRow struct {
	Key         string
	Port        uint32
	UserID      uint64
	Requests    uint64
	Bytes       uint64
	OriginBytes uint64
}

// scopeFilters restrict a search to the window and to whose logs may be read; this is the only
// place the user filter is written. / R-ES-01
func scopeFilters(userID uint64, allUsers bool, from, to time.Time) ([]any, error) {
	if allUsers == (userID != 0) {
		return nil, fmt.Errorf("ES_SCOPE_INVALID")
	}
	if !from.Before(to) {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters := []any{map[string]any{"range": map[string]any{"@timestamp": map[string]any{
		"gte": from.UTC().Format(time.RFC3339), "lt": to.UTC().Format(time.RFC3339)}}}}
	if !allUsers {
		filters = append(filters, map[string]any{"term": map[string]any{"user_id": userID}})
	}
	return filters, nil
}

// clientFacing leaves out the second layer's records of requests the first layer already logged.
func clientFacing() any {
	return map[string]any{"bool": map[string]any{"must_not": map[string]any{"term": map[string]any{"layer": "L2"}}}}
}

// wildcard matches a keyword anywhere in a field, taking its characters literally.
func wildcard(field, keyword string) any {
	escaped := strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`).Replace(keyword)
	return map[string]any{"wildcard": map[string]any{field: map[string]any{"value": "*" + escaped + "*", "case_insensitive": true}}}
}

// keywordFilter matches the keyword against what the dimension ranks. A client address takes an
// address or a CIDR range; ok is false when nothing can match.
func keywordFilter(fields []string, keyword string) (filter any, ok bool) {
	if fields[0] == "client_ip" {
		if _, err := netip.ParsePrefix(keyword); err != nil {
			if _, err = netip.ParseAddr(keyword); err != nil {
				return nil, false
			}
		}
		return map[string]any{"term": map[string]any{"client_ip": keyword}}, true
	}
	matches := []any{}
	for _, field := range fields {
		matches = append(matches, wildcard(field, keyword))
	}
	return map[string]any{"bool": map[string]any{"should": matches, "minimum_should_match": 1}}, true
}

// errNothingMatches marks a keyword no record can match.
var errNothingMatches = fmt.Errorf("ES_KEYWORD_MATCHES_NOTHING")

// keywordLimit bounds what a wildcard search is given.
const keywordLimit = 200

// rankingBody builds the search.
func rankingBody(q RankingQuery) (map[string]any, error) {
	filters, err := scopeFilters(q.UserID, q.AllUsers, q.From, q.To)
	if err != nil {
		return nil, err
	}
	dimension, known := rankedFields[q.Dimension]
	if !known || q.Size <= 0 || q.Size > 100 || len(q.Keyword) > keywordLimit {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters = append(filters, clientFacing())
	if q.Keyword != "" {
		filter, ok := keywordFilter(dimension.fields, q.Keyword)
		if !ok {
			return nil, errNothingMatches
		}
		filters = append(filters, filter)
	}
	if dimension.skipEmpty {
		filters = append(filters, map[string]any{"bool": map[string]any{"filter": map[string]any{"exists": map[string]any{"field": dimension.fields[0]}},
			"must_not": map[string]any{"term": map[string]any{dimension.fields[0]: ""}}}})
	}
	// Ranked by owner and object, so the same name under two accounts stays two rows. / R-STAT-02
	terms := []any{map[string]any{"field": "user_id", "missing": 0}}
	for _, field := range dimension.fields {
		term := map[string]any{"field": field}
		if dimension.unknownRegion {
			term["missing"] = UnknownRegion
		}
		terms = append(terms, term)
	}
	traffic := map[string]any{"bytes": map[string]any{"sum": map[string]any{"field": "bytes_sent"}},
		"origin": map[string]any{"sum": map[string]any{"field": "origin_bytes"}}}
	top := map[string]any{"multi_terms": map[string]any{"terms": terms, "size": q.Size}, "aggs": traffic}
	aggs := map[string]any{"ranked": map[string]any{"filter": map[string]any{"match_all": map[string]any{}}, "aggs": map[string]any{"top": top}}}
	if q.Dimension == RankDomain {
		// Requests no site matched are one row per port, not one per made-up Host header.
		matched := map[string]any{"exists": map[string]any{"field": "site_id"}}
		aggs["ranked"].(map[string]any)["filter"] = matched
		if q.AllUsers && q.Keyword == "" {
			aggs["unmatched"] = map[string]any{
				"filter": map[string]any{"bool": map[string]any{"must_not": matched}},
				"aggs":   map[string]any{"top": map[string]any{"terms": map[string]any{"field": "server_port", "size": q.Size}, "aggs": traffic}},
			}
		}
	}
	return map[string]any{"size": 0, "query": map[string]any{"bool": map[string]any{"filter": filters}}, "aggs": aggs}, nil
}

type rankingBucket struct {
	Key    json.RawMessage `json:"key"`
	Count  uint64          `json:"doc_count"`
	Bytes  sumValue        `json:"bytes"`
	Origin sumValue        `json:"origin"`
}

type sumValue struct {
	Value float64 `json:"value"`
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
	if errors.Is(err, errNothingMatches) {
		return []RankingRow{}, nil
	}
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
		rows = append(rows, RankingRow{Key: name, UserID: owner, Requests: bucket.Count, Bytes: uint64(bucket.Bytes.Value), OriginBytes: uint64(bucket.Origin.Value)})
	}
	for _, bucket := range result.Aggregations["unmatched"].Top.Buckets {
		var port uint32
		if err := json.Unmarshal(bucket.Key, &port); err != nil {
			return nil, fmt.Errorf("ES_RESPONSE_INVALID")
		}
		rows = append(rows, RankingRow{Port: port, Requests: bucket.Count, Bytes: uint64(bucket.Bytes.Value), OriginBytes: uint64(bucket.Origin.Value)})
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
