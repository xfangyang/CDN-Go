package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Log kinds that can be searched and downloaded. / M8-04, M8-05
const (
	LogAccess = "ACCESS"
	LogStream = "STREAM"
	LogWAF    = "WAF"
)

var logStreams = map[string]string{LogAccess: "cdn-access", LogStream: "cdn-stream-access", LogWAF: "cdn-waf"}

// MaxLogWindow is how far a paged search may reach: page × size past it needs a narrower search or a download.
const MaxLogWindow = 10000

// LogQuery selects raw log lines. Either AllUsers is set or UserID names the one account. / R-ES-01
type LogQuery struct {
	Kind     string
	UserID   uint64
	AllUsers bool
	From, To time.Time

	Host       string // exact
	URI        string // contained
	ClientIP   string // address or CIDR range
	Status     uint32
	Cache      string
	NodeID     uint64
	Port       uint32
	AttackType string
	Action     string
	RequestID  string
	// Dimension and Value narrow to one ranked object, for the "view logs" link of a ranking.
	Dimension, Value string
}

// Line is one log line as stored; readers take the fields of their kind from it.
type Line map[string]any

// Text is the field as text; numbers are written without a fraction.
func (l Line) Text(name string) string {
	switch v := l[name].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

// Number is the field as a number; the node writes identifiers as text. Zero when absent.
func (l Line) Number(name string) float64 {
	switch v := l[name].(type) {
	case float64:
		return v
	case string:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0
		}
		return n
	}
	return 0
}

// Uint is Number for identifiers and counts.
func (l Line) Uint(name string) uint64 {
	n := l.Number(name)
	if n <= 0 {
		return 0
	}
	return uint64(n)
}

// ParseClientIP reports whether the text is an address or a CIDR range.
func ParseClientIP(text string) bool {
	if _, err := netip.ParsePrefix(text); err == nil {
		return true
	}
	_, err := netip.ParseAddr(text)
	return err == nil
}

// logFilters builds the conditions of a search. The user filter comes from scopeFilters only.
func logFilters(q LogQuery) ([]any, error) {
	if _, ok := logStreams[q.Kind]; !ok {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters, err := scopeFilters(q.UserID, q.AllUsers, q.From, q.To)
	if err != nil {
		return nil, err
	}
	for _, text := range []string{q.Host, q.URI, q.ClientIP, q.Cache, q.AttackType, q.Action, q.RequestID, q.Value} {
		if len(text) > keywordLimit {
			return nil, fmt.Errorf("ES_QUERY_INVALID")
		}
	}
	term := func(field string, value any) {
		filters = append(filters, map[string]any{"term": map[string]any{field: value}})
	}
	if q.ClientIP != "" {
		if !ParseClientIP(q.ClientIP) {
			return nil, errNothingMatches
		}
		term("client_ip", q.ClientIP)
	}
	if q.NodeID != 0 {
		term("node_id", q.NodeID)
	}
	switch q.Kind {
	case LogStream:
		if q.Port != 0 {
			term("server_port", q.Port)
		}
		return filters, nil
	case LogWAF:
		if q.Host != "" {
			term("host", strings.ToLower(q.Host))
		}
		if q.URI != "" {
			filters = append(filters, wildcard("uri", q.URI))
		}
		if q.AttackType != "" {
			term("attack_type", q.AttackType)
		}
		if q.Action != "" {
			term("action", q.Action)
		}
		if q.RequestID != "" {
			term("request_id", q.RequestID)
		}
		return filters, nil
	}
	// The hop between two layers is not a visitor's request. / §10.11
	filters = append(filters, clientFacing())
	if q.Host != "" {
		term("host", strings.ToLower(q.Host))
	}
	if q.URI != "" {
		filters = append(filters, wildcard("uri", q.URI))
	}
	if q.Status != 0 {
		term("status", q.Status)
	}
	if q.Cache != "" {
		term("cache_status", strings.ToUpper(q.Cache))
	}
	if q.Port != 0 {
		term("server_port", q.Port)
	}
	if q.RequestID != "" {
		term("request_id", q.RequestID)
	}
	if q.Value != "" {
		extra, err := dimensionFilters(q.Dimension, q.Value)
		if err != nil {
			return nil, err
		}
		filters = append(filters, extra...)
	}
	return filters, nil
}

// dimensionFilters narrows to the object of one ranking row. A URL row is host followed by path,
// and an address row is shown with its last part hidden. / R-STAT-05
func dimensionFilters(dimension, value string) ([]any, error) {
	ranked, ok := rankedFields[dimension]
	if !ok {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	term := func(field, value string) any { return map[string]any{"term": map[string]any{field: value}} }
	switch dimension {
	case RankURL:
		slash := strings.IndexByte(value, '/')
		if slash < 0 {
			return nil, errNothingMatches
		}
		return []any{term("host", value[:slash]), term("uri_path", value[slash:])}, nil
	case RankIP:
		if masked, found := strings.CutSuffix(value, ".*"); found {
			value = masked + ".0/24"
		}
		if !ParseClientIP(value) {
			return nil, errNothingMatches
		}
	}
	return []any{term(ranked.fields[0], value)}, nil
}

type searchHits struct {
	PIT  string `json:"pit_id"`
	Hits struct {
		Total struct {
			Value uint64 `json:"value"`
		} `json:"total"`
		Hits []struct {
			Source Line              `json:"_source"`
			Sort   []json.RawMessage `json:"sort"`
		} `json:"hits"`
	} `json:"hits"`
}

func lines(result searchHits) []Line {
	out := make([]Line, 0, len(result.Hits.Hits))
	for _, hit := range result.Hits.Hits {
		out = append(out, hit.Source)
	}
	return out
}

func newestFirst(kind string) []any {
	order := []any{map[string]any{"@timestamp": "desc"}}
	if kind != LogStream {
		order = append(order, map[string]any{"request_id": map[string]any{"order": "desc", "unmapped_type": "keyword"}})
	}
	return order
}

// Logs returns one page, newest first, and how many lines match in all.
// A missing log stream means no logs yet, not a failure.
func (c *Client) Logs(ctx context.Context, q LogQuery, offset, size int) ([]Line, uint64, error) {
	if offset < 0 || size <= 0 || size > 100 || offset+size > MaxLogWindow {
		return nil, 0, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters, err := logFilters(q)
	if err == errNothingMatches {
		return []Line{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	body := map[string]any{"from": offset, "size": size, "track_total_hits": true, "sort": newestFirst(q.Kind),
		"query": map[string]any{"bool": map[string]any{"filter": filters}}}
	var result searchHits
	err = c.request(ctx, "POST", "/"+logStreams[q.Kind]+"/_search?ignore_unavailable=true&allow_no_indices=true&filter_path=hits.total.value,hits.hits._source", body, &result)
	if status(err, 404) {
		return []Line{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	return lines(result), result.Hits.Total.Value, nil
}

// EachLog passes every matching line to use, newest first, reading a fixed snapshot of the store so
// that lines arriving meanwhile neither repeat nor shift others. It stops after limit lines and
// reports whether more were left. / §11.3
func (c *Client) EachLog(ctx context.Context, q LogQuery, limit int, use func(Line) error) (truncated bool, err error) {
	filters, err := logFilters(q)
	if err == errNothingMatches {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var opened struct {
		ID string `json:"id"`
	}
	err = c.request(ctx, "POST", "/"+logStreams[q.Kind]+"/_pit?keep_alive=2m&ignore_unavailable=true", nil, &opened)
	if status(err, 404) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	pit := opened.ID
	defer func() {
		// Best effort: an open snapshot expires by itself after keep_alive.
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = c.request(closing, "DELETE", "/_pit", map[string]any{"id": pit}, nil)
	}()
	const batch = 2000
	var after []json.RawMessage
	read := 0
	for {
		body := map[string]any{"size": batch, "track_total_hits": false, "query": map[string]any{"bool": map[string]any{"filter": filters}},
			"pit":  map[string]any{"id": pit, "keep_alive": "2m"},
			"sort": []any{map[string]any{"@timestamp": "desc"}, map[string]any{"_shard_doc": "desc"}}}
		if after != nil {
			body["search_after"] = after
		}
		var result searchHits
		if err = c.request(ctx, "POST", "/_search?filter_path=pit_id,hits.hits._source,hits.hits.sort", body, &result); err != nil {
			return false, err
		}
		if result.PIT != "" {
			pit = result.PIT
		}
		for _, hit := range result.Hits.Hits {
			if read == limit {
				return true, nil
			}
			if err = use(hit.Source); err != nil {
				return false, err
			}
			read++
		}
		if len(result.Hits.Hits) < batch {
			return false, nil
		}
		after = result.Hits.Hits[len(result.Hits.Hits)-1].Sort
	}
}

// WAFStep is what the rules did in one step of the trend.
type WAFStep struct {
	Time              time.Time
	Blocked, Observed uint64
}

// WAFTypeCount is one attack type and how often it was seen.
type WAFTypeCount struct {
	Type  string
	Count uint64
}

// WAFSummary is the security overview. / §9.17
type WAFSummary struct {
	Total, Blocked, Observed, ClientIPs uint64
	Trend                               []WAFStep
	Types                               []WAFTypeCount
}

// WAFSummary aggregates the WAF log. Only Host narrows it besides the scope and the range.
func (c *Client) WAFSummary(ctx context.Context, q LogQuery, step time.Duration) (WAFSummary, error) {
	q.Kind = LogWAF
	filters, err := logFilters(q)
	if err == errNothingMatches {
		return WAFSummary{}, nil
	}
	if err != nil || step < time.Minute {
		return WAFSummary{}, fmt.Errorf("ES_QUERY_INVALID")
	}
	action := func(name string) any {
		return map[string]any{"filter": map[string]any{"term": map[string]any{"action": name}}}
	}
	actions := map[string]any{"blocked": action("block"), "observed": action("observe")}
	body := map[string]any{"size": 0, "track_total_hits": true, "query": map[string]any{"bool": map[string]any{"filter": filters}},
		"aggs": map[string]any{
			"blocked": action("block"), "observed": action("observe"),
			"ips":   map[string]any{"cardinality": map[string]any{"field": "client_ip", "precision_threshold": 40000}},
			"types": map[string]any{"terms": map[string]any{"field": "attack_type", "size": 20}},
			"trend": map[string]any{"date_histogram": map[string]any{"field": "@timestamp", "fixed_interval": fmt.Sprintf("%ds", int(step.Seconds()))}, "aggs": actions},
		}}
	type count struct {
		Count uint64 `json:"doc_count"`
	}
	var result struct {
		Hits struct {
			Total struct {
				Value uint64 `json:"value"`
			} `json:"total"`
		} `json:"hits"`
		Aggregations struct {
			Blocked  count `json:"blocked"`
			Observed count `json:"observed"`
			IPs      struct {
				Value uint64 `json:"value"`
			} `json:"ips"`
			Types struct {
				Buckets []struct {
					Key   string `json:"key"`
					Count uint64 `json:"doc_count"`
				} `json:"buckets"`
			} `json:"types"`
			Trend struct {
				Buckets []struct {
					Key      int64 `json:"key"`
					Blocked  count `json:"blocked"`
					Observed count `json:"observed"`
				} `json:"buckets"`
			} `json:"trend"`
		} `json:"aggregations"`
	}
	err = c.request(ctx, "POST", "/cdn-waf/_search?ignore_unavailable=true&allow_no_indices=true&filter_path=hits.total.value,aggregations", body, &result)
	if status(err, 404) {
		return WAFSummary{}, nil
	}
	if err != nil {
		return WAFSummary{}, err
	}
	out := WAFSummary{Total: result.Hits.Total.Value, Blocked: result.Aggregations.Blocked.Count,
		Observed: result.Aggregations.Observed.Count, ClientIPs: result.Aggregations.IPs.Value}
	for _, b := range result.Aggregations.Trend.Buckets {
		out.Trend = append(out.Trend, WAFStep{Time: time.UnixMilli(b.Key).UTC(), Blocked: b.Blocked.Count, Observed: b.Observed.Count})
	}
	for _, b := range result.Aggregations.Types.Buckets {
		out.Types = append(out.Types, WAFTypeCount{Type: b.Key, Count: b.Count})
	}
	return out, nil
}
