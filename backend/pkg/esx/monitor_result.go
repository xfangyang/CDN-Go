package esx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

const monitorStream = "cdn-monitor-result"
const monitorTemplate = "cdn-monitor-result-m405-v1"
const monitorPolicy = "cdn-go-m405-monitor-no-delete-v1"

// MonitorResultDocument is an immutable projection of one committed PG result.
// Index must be saved in PG before the first write. It stays fixed on retries,
// including after rollover; an unavailable original index is an error, never a
// reason to choose a new destination and duplicate history. / M4-05, U-063.
type MonitorResultDocument struct {
	ID, Index                                                string
	ReceivedAt, CheckedAt                                    time.Time
	PointID, TargetID, RoundID, TargetVersion, PolicyVersion uint64
	AssignmentVersion, NodeID, NodeIPID                      uint64
	IP, Protocol, Receipt, ErrorCode                         string
	Success                                                  bool
	LatencyMS                                                uint64
}

func monitorProperties() map[string]any {
	properties := map[string]any{
		"@timestamp": map[string]any{"type": "date_nanos"},
		"checked_at": map[string]any{"type": "date_nanos"},
		"ip":         map[string]any{"type": "ip"},
		"success":    map[string]any{"type": "boolean"},
		"latency_ms": map[string]any{"type": "long"},
	}
	for _, name := range []string{"document_id", "point_id", "target_id", "round_id", "target_version", "policy_version", "assignment_version", "node_id", "node_ip_id", "protocol", "receipt", "error_code"} {
		properties[name] = map[string]any{"type": "keyword"}
	}
	return properties
}

func monitorResultTemplate() map[string]any {
	return map[string]any{
		"index_patterns": []string{monitorStream}, "data_stream": map[string]any{}, "priority": 500,
		"_meta": map[string]any{"cdn_go_schema_version": 1},
		"template": map[string]any{
			"settings": map[string]any{"index.lifecycle.name": monitorPolicy, "number_of_shards": 1, "number_of_replicas": 0},
			"mappings": map[string]any{"dynamic": "strict", "properties": monitorProperties()},
		},
	}
}

func monitorBackingIndex(index string) bool {
	if !strings.HasPrefix(index, ".ds-"+monitorStream+"-") || len(index) > 255 {
		return false
	}
	for _, r := range index {
		if !strings.ContainsRune(".abcdefghijklmnopqrstuvwxyz0123456789-_", r) {
			return false
		}
	}
	return true
}

// MonitorResultWriteIndex prepares only this resource. It does not change the
// two telemetry streams, their TSDS contract, or the Filebeat API key's scope.
func (c *Client) MonitorResultWriteIndex(ctx context.Context) (string, error) {
	if c == nil {
		return "", fmt.Errorf("MONITOR_ES_UNCONFIGURED")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureMonitorPolicy(ctx); err != nil {
		return "", err
	}
	if err := c.ensureMonitorTemplate(ctx); err != nil {
		return "", err
	}
	indices, err := c.monitorIndices(ctx)
	if status(err, 404) {
		err = c.request(ctx, "PUT", "/_data_stream/"+monitorStream, nil, nil)
		if err != nil && !status(err, 400) {
			return "", err
		}
		indices, err = c.monitorIndices(ctx)
	}
	if err != nil {
		return "", err
	}
	return indices[len(indices)-1], nil
}

func (c *Client) ensureMonitorPolicy(ctx context.Context) error {
	var existing map[string]struct {
		Policy struct {
			Phases map[string]json.RawMessage `json:"phases"`
		} `json:"policy"`
	}
	err := c.request(ctx, "GET", "/_ilm/policy/"+monitorPolicy, nil, &existing)
	if status(err, 404) {
		body := map[string]any{"policy": map[string]any{
			"_meta":  map[string]any{"cdn_go_schema_version": 1},
			"phases": map[string]any{"hot": map[string]any{"actions": map[string]any{}}},
		}}
		if err = c.request(ctx, "PUT", "/_ilm/policy/"+monitorPolicy, body, nil); err != nil {
			return err
		}
		err = c.request(ctx, "GET", "/_ilm/policy/"+monitorPolicy, nil, &existing)
	}
	if err != nil {
		return err
	}
	phases := existing[monitorPolicy].Policy.Phases
	if len(phases) != 1 || len(phases["hot"]) == 0 {
		return fmt.Errorf("MONITOR_ES_POLICY_INCOMPATIBLE")
	}
	var hot struct {
		Actions map[string]json.RawMessage `json:"actions"`
	}
	if json.Unmarshal(phases["hot"], &hot) != nil || hot.Actions == nil || len(hot.Actions) != 0 {
		return fmt.Errorf("MONITOR_ES_POLICY_INCOMPATIBLE")
	}
	return nil
}

func (c *Client) ensureMonitorTemplate(ctx context.Context) error {
	var existing struct {
		Templates []struct {
			Name  string `json:"name"`
			Value struct {
				Patterns   []string       `json:"index_patterns"`
				DataStream map[string]any `json:"data_stream"`
				Priority   int            `json:"priority"`
				Meta       map[string]int `json:"_meta"`
				Template   struct {
					Settings map[string]any `json:"settings"`
					Mappings struct {
						Dynamic    string         `json:"dynamic"`
						Properties map[string]any `json:"properties"`
					} `json:"mappings"`
				} `json:"template"`
			} `json:"index_template"`
		} `json:"index_templates"`
	}
	err := c.request(ctx, "GET", "/_index_template/"+monitorTemplate, nil, &existing)
	if status(err, 404) {
		if err = c.request(ctx, "PUT", "/_index_template/"+monitorTemplate, monitorResultTemplate(), nil); err != nil {
			return err
		}
		err = c.request(ctx, "GET", "/_index_template/"+monitorTemplate, nil, &existing)
	}
	if err != nil {
		return err
	}
	if len(existing.Templates) != 1 || existing.Templates[0].Name != monitorTemplate {
		return fmt.Errorf("MONITOR_ES_TEMPLATE_INCOMPATIBLE")
	}
	t := existing.Templates[0].Value
	if len(t.Patterns) != 1 || t.Patterns[0] != monitorStream || t.DataStream == nil || t.Priority != 500 || t.Meta["cdn_go_schema_version"] != 1 || t.Template.Mappings.Dynamic != "strict" || setting(t.Template.Settings, "index.lifecycle.name") != monitorPolicy || setting(t.Template.Settings, "index.mode") == "time_series" {
		return fmt.Errorf("MONITOR_ES_TEMPLATE_INCOMPATIBLE")
	}
	expected, err := json.Marshal(monitorProperties())
	if err != nil {
		return err
	}
	actual, err := json.Marshal(t.Template.Mappings.Properties)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("MONITOR_ES_TEMPLATE_INCOMPATIBLE")
	}
	return nil
}

func (c *Client) monitorIndices(ctx context.Context) ([]string, error) {
	var result struct {
		Streams []struct {
			Name     string `json:"name"`
			Template string `json:"template"`
			Indices  []struct {
				Name string `json:"index_name"`
			} `json:"indices"`
		} `json:"data_streams"`
	}
	if err := c.request(ctx, "GET", "/_data_stream/"+monitorStream, nil, &result); err != nil {
		return nil, err
	}
	if len(result.Streams) != 1 || result.Streams[0].Name != monitorStream || result.Streams[0].Template != monitorTemplate || len(result.Streams[0].Indices) == 0 {
		return nil, fmt.Errorf("MONITOR_ES_STREAM_INCOMPATIBLE")
	}
	indices := make([]string, 0, len(result.Streams[0].Indices))
	for _, item := range result.Streams[0].Indices {
		if !monitorBackingIndex(item.Name) || slices.Contains(indices, item.Name) {
			return nil, fmt.Errorf("MONITOR_ES_BACKING_INDEX_INVALID")
		}
		indices = append(indices, item.Name)
	}
	return indices, nil
}

func monitorDocument(d MonitorResultDocument) (json.RawMessage, error) {
	id, err := strconv.ParseUint(d.ID, 10, 64)
	if err != nil || id == 0 || id > math.MaxInt64 || strconv.FormatUint(id, 10) != d.ID || !monitorBackingIndex(d.Index) || d.ReceivedAt.IsZero() || d.CheckedAt.IsZero() || d.PointID == 0 || d.TargetID == 0 || d.RoundID == 0 || d.TargetVersion == 0 || d.PolicyVersion == 0 || d.AssignmentVersion == 0 || d.NodeID == 0 || d.LatencyMS > math.MaxInt64 {
		return nil, fmt.Errorf("MONITOR_ES_DOCUMENT_INVALID")
	}
	if ip, err := netip.ParseAddr(d.IP); err != nil || ip.Zone() != "" || !slices.Contains([]string{"HTTP", "HTTPS", "TCP", "PING"}, d.Protocol) || !slices.Contains([]string{"ACCEPTED", "LATE", "INVALIDATED", "DUPLICATE"}, d.Receipt) || len(d.ErrorCode) > 128 {
		return nil, fmt.Errorf("MONITOR_ES_DOCUMENT_INVALID")
	}
	for _, r := range d.ErrorCode {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_:-", r) {
			return nil, fmt.Errorf("MONITOR_ES_DOCUMENT_INVALID")
		}
	}
	values := map[string]any{
		"@timestamp": d.ReceivedAt.UTC().Format(time.RFC3339Nano), "checked_at": d.CheckedAt.UTC().Format(time.RFC3339Nano),
		"document_id": d.ID, "point_id": strconv.FormatUint(d.PointID, 10), "target_id": strconv.FormatUint(d.TargetID, 10),
		"round_id": strconv.FormatUint(d.RoundID, 10), "target_version": strconv.FormatUint(d.TargetVersion, 10),
		"policy_version": strconv.FormatUint(d.PolicyVersion, 10), "assignment_version": strconv.FormatUint(d.AssignmentVersion, 10),
		"node_id": strconv.FormatUint(d.NodeID, 10), "node_ip_id": strconv.FormatUint(d.NodeIPID, 10),
		"ip": d.IP, "protocol": d.Protocol, "receipt": d.Receipt, "error_code": d.ErrorCode,
		"success": d.Success, "latency_ms": d.LatencyMS,
	}
	return json.Marshal(values)
}

// ProjectMonitorResults creates immutable facts and reads every full document
// back. A create-only upsert inserts the exact fact when absent and executes
// only a noop when present. This supported backing-index update operation never
// replaces an existing source, including concurrent retries. Every result,
// including a noop or a concurrent version conflict, needs exact full readback.
func (c *Client) ProjectMonitorResults(ctx context.Context, docs []MonitorResultDocument) error {
	if c == nil {
		return fmt.Errorf("MONITOR_ES_UNCONFIGURED")
	}
	if len(docs) == 0 || len(docs) > 256 {
		return fmt.Errorf("MONITOR_ES_BATCH_INVALID")
	}
	prepared := make([]json.RawMessage, len(docs))
	seen := make(map[string]bool, len(docs))
	for i, d := range docs {
		var err error
		prepared[i], err = monitorDocument(d)
		if err != nil {
			return err
		}
		if seen[d.ID] {
			return fmt.Errorf("MONITOR_ES_BATCH_INVALID")
		}
		seen[d.ID] = true
	}
	indices, err := c.monitorIndices(ctx)
	if err != nil {
		return err
	}
	var body []byte
	for i, d := range docs {
		if !slices.Contains(indices, d.Index) {
			return fmt.Errorf("MONITOR_ES_ORIGINAL_INDEX_UNAVAILABLE")
		}
		header, err := json.Marshal(map[string]any{"update": map[string]any{"_index": d.Index, "_id": d.ID}})
		if err != nil {
			return err
		}
		upsert, err := json.Marshal(map[string]any{
			"script":          map[string]string{"lang": "painless", "source": "ctx.op = 'noop'"},
			"scripted_upsert": false, "upsert": prepared[i],
		})
		if err != nil {
			return err
		}
		body = append(body, header...)
		body = append(body, '\n')
		body = append(body, upsert...)
		body = append(body, '\n')
	}
	var result struct {
		Items []map[string]struct {
			Status int    `json:"status"`
			Index  string `json:"_index"`
			ID     string `json:"_id"`
			Result string `json:"result"`
			Error  struct {
				Type string `json:"type"`
			} `json:"error"`
		} `json:"items"`
	}
	// GET below is realtime. Do not force a search refresh or require maintenance
	// privileges merely to acknowledge a durable, exactly verified projection.
	if err = c.request(ctx, "POST", "/_bulk?timeout=5s", ndjson(body), &result); err != nil {
		return err
	}
	if len(result.Items) != len(docs) {
		return fmt.Errorf("MONITOR_ES_BULK_RESPONSE_INVALID")
	}
	for i, d := range docs {
		item, ok := result.Items[i]["update"]
		if !ok || len(result.Items[i]) != 1 || item.ID != d.ID || item.Index != d.Index {
			return fmt.Errorf("MONITOR_ES_BULK_IDENTITY_INVALID")
		}
		if (item.Status != 201 || item.Result != "created") && (item.Status != 200 || item.Result != "noop") && (item.Status != 409 || item.Error.Type != "version_conflict_engine_exception") {
			return &Failure{Status: item.Status}
		}
		var readback struct {
			Index  string          `json:"_index"`
			ID     string          `json:"_id"`
			Found  bool            `json:"found"`
			Source json.RawMessage `json:"_source"`
		}
		if err = c.request(ctx, "GET", "/"+d.Index+"/_doc/"+d.ID, nil, &readback); err != nil {
			return err
		}
		if !readback.Found || readback.Index != d.Index || readback.ID != d.ID || !monitorJSONEqual(prepared[i], readback.Source) {
			return fmt.Errorf("MONITOR_ES_DOCUMENT_CONFLICT")
		}
	}
	return nil
}

func monitorJSONEqual(a, b []byte) bool {
	var left, right map[string]json.RawMessage
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil || len(left) != len(right) {
		return false
	}
	for key, value := range left {
		var expected, actual bytes.Buffer
		if json.Compact(&expected, value) != nil || json.Compact(&actual, right[key]) != nil || !bytes.Equal(expected.Bytes(), actual.Bytes()) {
			return false
		}
	}
	return true
}
