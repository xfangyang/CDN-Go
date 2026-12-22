package esx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// M8-04 / §9.17: rankings of port forwarding from the stream logs.

// Port ranking dimensions.
const (
	RankPort = "PORT"
	RankCity = "CITY"
)

var portFields = map[string][]string{
	RankPort: {"server_port", "protocol"}, RankIP: {"client_ip"}, RankCountry: {"country"},
	RankProvince: {"province"}, RankCity: {"city"}, RankISP: {"isp"},
}

// PortRankingQuery asks for the busiest objects in [From, To). Port narrows to one listening
// port; either AllUsers is set or UserID names the one account. / R-ES-01
type PortRankingQuery struct {
	UserID    uint64
	AllUsers  bool
	From, To  time.Time
	Dimension string
	Size      int
	Keyword   string
	Port      uint32
}

// PortRankingRow is one ranked object; Port and Protocol are set for RankPort only.
type PortRankingRow struct {
	Key         string
	Port        uint32
	Protocol    string
	UserID      uint64
	Connections uint64
	BytesOut    uint64
	BytesIn     uint64
}

func portRankingBody(q PortRankingQuery) (map[string]any, error) {
	filters, err := scopeFilters(q.UserID, q.AllUsers, q.From, q.To)
	if err != nil {
		return nil, err
	}
	fields, known := portFields[q.Dimension]
	if !known || q.Size <= 0 || q.Size > 100 || len(q.Keyword) > keywordLimit {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters = append(filters, clientFacing())
	if q.Port != 0 {
		filters = append(filters, map[string]any{"term": map[string]any{"server_port": q.Port}})
	}
	if q.Keyword != "" {
		if q.Dimension == RankPort {
			port, e := strconv.ParseUint(q.Keyword, 10, 16)
			if e != nil {
				return nil, errNothingMatches
			}
			filters = append(filters, map[string]any{"term": map[string]any{"server_port": port}})
		} else {
			filter, ok := keywordFilter(fields, q.Keyword)
			if !ok {
				return nil, errNothingMatches
			}
			filters = append(filters, filter)
		}
	}
	terms := []any{map[string]any{"field": "user_id", "missing": 0}}
	for _, field := range fields {
		term := map[string]any{"field": field}
		if field == "country" || field == "province" || field == "city" || field == "isp" {
			term["missing"] = UnknownRegion
		}
		terms = append(terms, term)
	}
	sums := map[string]any{"bytes": map[string]any{"sum": map[string]any{"field": "bytes_sent"}},
		"received": map[string]any{"sum": map[string]any{"field": "bytes_received"}}}
	return map[string]any{"size": 0, "query": map[string]any{"bool": map[string]any{"filter": filters}},
		"aggs": map[string]any{"top": map[string]any{"multi_terms": map[string]any{"terms": terms, "size": q.Size}, "aggs": sums}}}, nil
}

// PortRanking returns the ranked rows, unordered beyond the store's connection-count order.
func (c *Client) PortRanking(ctx context.Context, q PortRankingQuery) ([]PortRankingRow, error) {
	body, err := portRankingBody(q)
	if errors.Is(err, errNothingMatches) {
		return []PortRankingRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	var result struct {
		Aggregations struct {
			Top struct {
				Buckets []struct {
					Key      []json.RawMessage `json:"key"`
					Count    uint64            `json:"doc_count"`
					Bytes    sumValue          `json:"bytes"`
					Received sumValue          `json:"received"`
				} `json:"buckets"`
			} `json:"top"`
		} `json:"aggregations"`
	}
	err = c.request(ctx, "POST", "/cdn-stream-access/_search?ignore_unavailable=true&allow_no_indices=true&filter_path=aggregations", body, &result)
	if status(err, 404) {
		return []PortRankingRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows := []PortRankingRow{}
	for _, bucket := range result.Aggregations.Top.Buckets {
		key := make([]string, len(bucket.Key))
		for i, part := range bucket.Key {
			var value any
			if json.Unmarshal(part, &value) != nil {
				return nil, fmt.Errorf("ES_RESPONSE_INVALID")
			}
			key[i] = rankingText(value)
		}
		if len(key) != len(portFields[q.Dimension])+1 {
			return nil, fmt.Errorf("ES_RESPONSE_INVALID")
		}
		owner, e := strconv.ParseUint(key[0], 10, 64)
		if e != nil {
			return nil, fmt.Errorf("ES_RESPONSE_INVALID")
		}
		row := PortRankingRow{UserID: owner, Connections: bucket.Count, BytesOut: uint64(bucket.Bytes.Value), BytesIn: uint64(bucket.Received.Value)}
		if q.Dimension == RankPort {
			port, e := strconv.ParseUint(key[1], 10, 16)
			if e != nil {
				return nil, fmt.Errorf("ES_RESPONSE_INVALID")
			}
			row.Port, row.Protocol = uint32(port), key[2]
		} else {
			row.Key = key[1]
		}
		rows = append(rows, row)
	}
	return rows, nil
}
