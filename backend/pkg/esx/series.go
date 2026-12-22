package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// M8-02 / §9.17: time series of website requests (access logs) and port forwarding (stream logs).

// SeriesQuery asks for [From, To) in buckets of Step. Host and Port narrow it; either AllUsers
// is set or UserID names the one account whose logs may be read. / R-ES-01
type SeriesQuery struct {
	UserID   uint64
	AllUsers bool
	From, To time.Time
	Step     time.Duration
	Host     string
	Port     uint32
}

// SeriesBucket is one step of a series. PeakMinute* are the largest single minute of the step,
// which is what bandwidth is computed from. / R-STAT-03, R-STAT-09
type SeriesBucket struct {
	Time            time.Time
	Requests        uint64
	Bytes           uint64
	PeakMinuteBytes uint64
	// Website requests.
	Hits                 uint64
	HitBytes             uint64
	Status2xx, Status3xx uint64
	Status4xx, Status5xx uint64
	ResponseSeconds      float64
	// By the status the last origin attempt answered.
	OriginStatus4xx, OriginStatus5xx uint64
	OriginBytes                      uint64
	PeakMinuteOriginBytes            uint64
	OriginSeconds                    float64
	OriginRequests                   uint64
	// Port forwarding: bytes received from clients.
	BytesIn uint64
}

// Series is the buckets and the time of the newest record in the window.
type Series struct {
	Buckets []SeriesBucket
	Latest  time.Time
}

// seriesLimit keeps the inner per-minute buckets under the store's bucket limit.
const seriesLimit = 31 * 24 * time.Hour

func seriesBody(q SeriesQuery, stream bool) (map[string]any, error) {
	filters, err := scopeFilters(q.UserID, q.AllUsers, q.From, q.To)
	if err != nil {
		return nil, err
	}
	if q.Step < time.Minute || q.Step%time.Minute != 0 || q.To.Sub(q.From) > seriesLimit || len(q.Host) > 253 || (stream && q.Host != "") {
		return nil, fmt.Errorf("ES_QUERY_INVALID")
	}
	filters = append(filters, clientFacing())
	if q.Host != "" {
		filters = append(filters, map[string]any{"term": map[string]any{"host": q.Host}})
	}
	if q.Port != 0 {
		filters = append(filters, map[string]any{"term": map[string]any{"server_port": q.Port}})
	}
	sum := func(field string) any { return map[string]any{"sum": map[string]any{"field": field}} }
	bytes := sum("bytes_sent")
	minute := map[string]any{"bytes": bytes}
	inner := map[string]any{"bytes": bytes, "peak": map[string]any{"max_bucket": map[string]any{"buckets_path": "minutes>bytes"}}}
	if stream {
		inner["received"] = sum("bytes_received")
	} else {
		minute["origin"] = sum("origin_bytes")
		inner["origin"] = sum("origin_bytes")
		inner["origin_peak"] = map[string]any{"max_bucket": map[string]any{"buckets_path": "minutes>origin"}}
		inner["origin_time"] = map[string]any{"stats": map[string]any{"field": "origin_time"}}
		// A hit is what the metering counts as one.
		inner["hits"] = map[string]any{"filter": map[string]any{"term": map[string]any{"cache_status": "HIT"}}, "aggs": map[string]any{"bytes": bytes}}
		for name, low := range map[string]int{"success": 200, "redirects": 300, "client_errors": 400, "server_errors": 500} {
			inner[name] = map[string]any{"filter": map[string]any{"range": map[string]any{"status": map[string]any{"gte": low, "lt": low + 100}}}}
		}
		inner["response_time"] = sum("request_time")
		// upstream_status lists every attempt ("502, 200"); the end of it is what the origin answered.
		for name, digit := range map[string]string{"origin_client_errors": "4", "origin_server_errors": "5"} {
			inner[name] = map[string]any{"filter": map[string]any{"regexp": map[string]any{"upstream_status": ".*" + digit + "[0-9]{2}"}}}
		}
	}
	inner["minutes"] = map[string]any{"date_histogram": map[string]any{"field": "@timestamp", "fixed_interval": "1m"}, "aggs": minute}
	points := map[string]any{
		"date_histogram": map[string]any{"field": "@timestamp", "fixed_interval": strconv.Itoa(int(q.Step/time.Minute)) + "m"},
		"aggs":           inner,
	}
	return map[string]any{"size": 0, "query": map[string]any{"bool": map[string]any{"filter": filters}},
		"aggs": map[string]any{"points": points, "latest": map[string]any{"max": map[string]any{"field": "@timestamp"}}}}, nil
}

type seriesResult struct {
	Aggregations struct {
		Latest struct {
			Value *float64 `json:"value"`
		} `json:"latest"`
		Points struct {
			Buckets []struct {
				Key        int64    `json:"key"`
				Count      uint64   `json:"doc_count"`
				Bytes      sumValue `json:"bytes"`
				Peak       peak     `json:"peak"`
				Received   sumValue `json:"received"`
				Origin     sumValue `json:"origin"`
				OriginPeak peak     `json:"origin_peak"`
				OriginTime struct {
					Count uint64  `json:"count"`
					Sum   float64 `json:"sum"`
				} `json:"origin_time"`
				Hits struct {
					Count uint64   `json:"doc_count"`
					Bytes sumValue `json:"bytes"`
				} `json:"hits"`
				Success            counted  `json:"success"`
				Redirects          counted  `json:"redirects"`
				ClientErrors       counted  `json:"client_errors"`
				ServerErrors       counted  `json:"server_errors"`
				ResponseTime       sumValue `json:"response_time"`
				OriginClientErrors counted  `json:"origin_client_errors"`
				OriginServerErrors counted  `json:"origin_server_errors"`
			} `json:"buckets"`
		} `json:"points"`
	} `json:"aggregations"`
}

type counted struct {
	Count uint64 `json:"doc_count"`
}

type peak struct {
	Value *float64 `json:"value"`
}

func (p peak) bytes() uint64 {
	if p.Value == nil || *p.Value < 0 {
		return 0
	}
	return uint64(*p.Value)
}

func (c *Client) series(ctx context.Context, q SeriesQuery, index string, stream bool) (Series, error) {
	body, err := seriesBody(q, stream)
	if err != nil {
		return Series{}, err
	}
	var result json.RawMessage
	err = c.request(ctx, "POST", "/"+index+"/_search?ignore_unavailable=true&allow_no_indices=true&filter_path=aggregations", body, &result)
	if status(err, 404) {
		return Series{}, nil // No log stream yet means no logs.
	}
	if err != nil {
		return Series{}, err
	}
	return seriesRows(result)
}

func seriesRows(raw json.RawMessage) (Series, error) {
	var result seriesResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return Series{}, fmt.Errorf("ES_RESPONSE_INVALID")
	}
	out := Series{Buckets: []SeriesBucket{}}
	if latest := result.Aggregations.Latest.Value; latest != nil {
		out.Latest = time.UnixMilli(int64(*latest)).UTC()
	}
	for _, b := range result.Aggregations.Points.Buckets {
		out.Buckets = append(out.Buckets, SeriesBucket{
			Time: time.UnixMilli(b.Key).UTC(), Requests: b.Count, Bytes: uint64(b.Bytes.Value), PeakMinuteBytes: b.Peak.bytes(),
			Hits: b.Hits.Count, HitBytes: uint64(b.Hits.Bytes.Value), Status4xx: b.ClientErrors.Count, Status5xx: b.ServerErrors.Count,
			Status2xx: b.Success.Count, Status3xx: b.Redirects.Count, ResponseSeconds: b.ResponseTime.Value,
			OriginStatus4xx: b.OriginClientErrors.Count, OriginStatus5xx: b.OriginServerErrors.Count,
			OriginBytes: uint64(b.Origin.Value), PeakMinuteOriginBytes: b.OriginPeak.bytes(),
			OriginSeconds: b.OriginTime.Sum, OriginRequests: b.OriginTime.Count, BytesIn: uint64(b.Received.Value),
		})
	}
	return out, nil
}

// TrafficSeries is the website series from the access logs.
func (c *Client) TrafficSeries(ctx context.Context, q SeriesQuery) (Series, error) {
	return c.series(ctx, q, "cdn-access", false)
}

// PortSeries is the port forwarding series from the stream logs; a record is one connection or
// session, counted when it ends.
func (c *Client) PortSeries(ctx context.Context, q SeriesQuery) (Series, error) {
	return c.series(ctx, q, "cdn-stream-access", true)
}
