package esx

import (
	"context"
	"encoding/json"
	"fmt"
)

const policy = "cdn-go-m3-no-delete-v1"

// Ensure creates only the two necessary streams and a policy without delete or
// rollover actions. It doesn't apply M8 retention defaults or alter existing policies.
func (c *Client) Ensure(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready {
		return nil
	}
	var existing map[string]struct {
		Policy struct {
			Phases map[string]json.RawMessage `json:"phases"`
		} `json:"policy"`
	}
	e := c.request(ctx, "GET", "/_ilm/policy/"+policy, nil, &existing)
	if e == nil {
		phases := existing[policy].Policy.Phases
		if phases == nil {
			return fmt.Errorf("ES_POLICY_INVALID")
		}
		if _, ok := phases["delete"]; ok {
			return fmt.Errorf("ES_POLICY_DELETE_NOT_ALLOWED")
		}
	}
	if status(e, 404) {
		e = c.request(ctx, "PUT", "/_ilm/policy/"+policy, map[string]any{"policy": map[string]any{"_meta": map[string]any{"cdn_go_schema_version": 1}, "phases": map[string]any{"hot": map[string]any{"actions": map[string]any{}}}}}, nil)
	}
	if e != nil {
		return e
	}
	for _, stream := range []string{"cdn-stat-minute", "cdn-node-metric"} {
		name := stream + "-m3-v1"
		e = c.request(ctx, "GET", "/_index_template/"+name, nil, new(map[string]any))
		if status(e, 404) {
			e = c.request(ctx, "PUT", "/_index_template/"+name, Template(stream), nil)
		}
		if e != nil {
			return e
		}
		if _, e = c.WriteIndex(ctx, stream); status(e, 404) {
			e = c.request(ctx, "PUT", "/_data_stream/"+stream, nil, nil)
			if status(e, 400) {
				_, e = c.WriteIndex(ctx, stream)
			}
		}
		if e != nil {
			return e
		}
	}
	c.ready = true
	return nil
}
func Template(stream string) map[string]any {
	if !validStream(stream) {
		panic(fmt.Sprintf("invalid fixed telemetry stream: %s", stream))
	}
	props := map[string]any{"@timestamp": map[string]any{"type": "date_nanos"}}
	strings := []string{"document_id", "node_id", "resource_type", "resource_id", "site_id", "stream_id", "user_id", "user_package_id", "boot_id", "agent_version", "openresty_version"}
	longs := []string{"requests", "body_bytes_out", "bytes_out", "bytes_in", "origin_bytes", "cache_hits", "status_2xx", "status_3xx", "status_4xx", "status_5xx", "blocked", "peak_connections", "memory_total_bytes", "memory_used_bytes", "disk_total_bytes", "disk_used_bytes", "connections", "network_received_bytes", "network_sent_bytes", "network_interval_ms", "applied_version", "revision"}
	for _, name := range strings {
		props[name] = map[string]any{"type": "keyword"}
	}
	for _, name := range longs {
		props[name] = map[string]any{"type": "long"}
	}
	for _, name := range []string{"cpu_percent", "load_one", "bandwidth_bps", "network_received_bps", "network_sent_bps"} {
		props[name] = map[string]any{"type": "double"}
	}
	props["revision"] = map[string]any{"type": "long", "time_series_dimension": true}
	props["document_id"] = map[string]any{"type": "keyword", "time_series_dimension": true}
	props["network_counter_reset"] = map[string]any{"type": "boolean"}
	return map[string]any{"index_patterns": []string{stream}, "data_stream": map[string]any{}, "priority": 500, "_meta": map[string]any{"cdn_go_schema_version": 1}, "template": map[string]any{"settings": map[string]any{"index.lifecycle.name": policy, "index.mode": "time_series", "index.routing_path": []string{"document_id", "revision"}, "index.look_back_time": "7d", "number_of_shards": 1, "number_of_replicas": 0}, "mappings": map[string]any{"dynamic": "strict", "properties": props}}}
}
