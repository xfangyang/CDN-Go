package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
)

// M3-07 / U-007: node keys can append only to these exact pre-created streams.
var nodeKeyName = regexp.MustCompile(`^cdn-go-node-[1-9][0-9]*-[a-f0-9-]{36}$`)

type NodeKey struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	APIKey string `json:"api_key"`
}

func NodeKeyRole() map[string]any {
	return map[string]any{"cluster": []string{"monitor"}, "indices": []any{map[string]any{"names": []string{"cdn-access", "cdn-stream-access", "cdn-waf"}, "privileges": []string{"create_doc"}}}}
}

func (c *Client) CreateNodeKey(ctx context.Context, name string) (*NodeKey, error) {
	if c == nil || !nodeKeyName.MatchString(name) {
		return nil, fmt.Errorf("ES_NODE_KEY_NAME_INVALID")
	}
	var result NodeKey
	if e := c.request(ctx, "POST", "/_security/api_key", map[string]any{"name": name, "role_descriptors": map[string]any{"cdn_node": NodeKeyRole()}}, &result); e != nil {
		return nil, e
	}
	if result.Name != name || !validKeyPart(result.ID) || !validKeyPart(result.APIKey) {
		return nil, fmt.Errorf("ES_NODE_KEY_RESPONSE_INVALID")
	}
	return &result, nil
}

func validKeyPart(value string) bool {
	return value != "" && len(value) <= 512 && !strings.ContainsAny(value, ":\r\n\x00")
}

// RevokeNodeKeyName also revokes keys whose creation response was lost. Exact
// names are durable before creation; no prefix/wildcard or arbitrary key is used.
func (c *Client) RevokeNodeKeyName(ctx context.Context, name string) error {
	if c == nil || !nodeKeyName.MatchString(name) {
		return fmt.Errorf("ES_NODE_KEY_NAME_INVALID")
	}
	var result struct {
		Errors *int `json:"error_count"`
	}
	if e := c.request(ctx, "DELETE", "/_security/api_key", map[string]any{"name": name, "owner": true}, &result); e != nil {
		return e
	}
	if result.Errors == nil || *result.Errors != 0 {
		return fmt.Errorf("ES_NODE_KEY_REVOCATION_FAILED")
	}
	var readback struct {
		Keys *[]struct {
			Name        string `json:"name"`
			Invalidated bool   `json:"invalidated"`
		} `json:"api_keys"`
	}
	if e := c.request(ctx, "GET", "/_security/api_key?owner=true&name="+url.QueryEscape(name), nil, &readback); e != nil {
		return e
	}
	if readback.Keys == nil {
		return fmt.Errorf("ES_NODE_KEY_REVOCATION_UNCONFIRMED")
	}
	for _, key := range *readback.Keys {
		if key.Name != name || !key.Invalidated {
			return fmt.Errorf("ES_NODE_KEY_REVOCATION_UNCONFIRMED")
		}
	}
	return nil
}

// NodeEndpoint exposes only the trusted public CA, never the master's account.
func (c *Client) NodeEndpoint() (string, []byte, error) {
	if c == nil {
		return "", nil, fmt.Errorf("ES_UNCONFIGURED")
	}
	raw, e := os.ReadFile(c.config.CAFile)
	if e != nil || len(raw) > 128<<10 {
		return "", nil, fmt.Errorf("ES_CA_UNAVAILABLE")
	}
	if c.config.NodeURL != "" {
		return strings.TrimSuffix(c.config.NodeURL, "/"), raw, nil
	}
	return c.config.URL, raw, nil
}

// nodeLogSchema is the version of NodeLogTemplate; raising it adds fields to existing streams.
const nodeLogSchema = 2

// nodeLogFieldsV2 are the fields M8 added. Adding fields is the only change an existing data
// stream accepts, and documents of older nodes simply lack them.
func nodeLogFieldsV2() map[string]any {
	return map[string]any{
		"origin_time": map[string]any{"type": "double"}, "origin_bytes": map[string]any{"type": "long"},
		"layer": map[string]any{"type": "keyword"}, "http_fingerprint": map[string]any{"type": "keyword"},
	}
}

// EnsureNodeLogStreams pre-creates only the necessary Filebeat streams and brings their
// mappings up to date. Retention is applied by SyncRetention.
func (c *Client) EnsureNodeLogStreams(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("ES_UNCONFIGURED")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var policies map[string]struct {
		Policy struct {
			Phases map[string]json.RawMessage `json:"phases"`
		} `json:"policy"`
	}
	e := c.request(ctx, "GET", "/_ilm/policy/"+policy, nil, &policies)
	if status(e, 404) {
		e = c.request(ctx, "PUT", "/_ilm/policy/"+policy, map[string]any{"policy": map[string]any{"_meta": map[string]any{"cdn_go_schema_version": 1}, "phases": map[string]any{"hot": map[string]any{"actions": map[string]any{}}}}}, nil)
	} else if e == nil {
		if policies[policy].Policy.Phases == nil {
			return fmt.Errorf("ES_POLICY_INVALID")
		}
		if _, ok := policies[policy].Policy.Phases["delete"]; ok {
			return fmt.Errorf("ES_POLICY_DELETE_NOT_ALLOWED")
		}
	}
	if e != nil {
		return e
	}
	for _, stream := range []string{"cdn-access", "cdn-stream-access", "cdn-waf"} {
		name := stream + "-m3-v1"
		var existing struct {
			Templates []struct {
				Name     string `json:"name"`
				Template struct {
					Meta     map[string]any `json:"_meta"`
					Patterns []string       `json:"index_patterns"`
					Template struct {
						Settings map[string]any `json:"settings"`
						Mappings struct {
							Dynamic string `json:"dynamic"`
						} `json:"mappings"`
					} `json:"template"`
				} `json:"index_template"`
			} `json:"index_templates"`
		}
		e = c.request(ctx, "GET", "/_index_template/"+name, nil, &existing)
		if status(e, 404) {
			e = c.request(ctx, "PUT", "/_index_template/"+name, NodeLogTemplate(stream), nil)
		} else if e == nil {
			if len(existing.Templates) != 1 || existing.Templates[0].Name != name {
				return fmt.Errorf("ES_NODE_LOG_TEMPLATE_INVALID")
			}
			t := existing.Templates[0].Template
			lifecycle := setting(t.Template.Settings, "index.lifecycle.name")
			if len(t.Patterns) != 1 || t.Patterns[0] != stream || t.Template.Mappings.Dynamic != "strict" || !ownLifecycle(lifecycle) {
				return fmt.Errorf("ES_NODE_LOG_TEMPLATE_INVALID")
			}
			if version, _ := t.Meta["cdn_go_schema_version"].(float64); version < nodeLogSchema {
				// The stream first: if it fails, the old template makes the next run try again.
				e = c.request(ctx, "PUT", "/"+stream+"/_mapping", map[string]any{"properties": nodeLogFieldsV2()}, nil)
				if e == nil || status(e, 404) {
					e = c.request(ctx, "PUT", "/_index_template/"+name, withLifecycle(NodeLogTemplate(stream), lifecycle), nil)
				}
			}
		}
		if e != nil {
			return e
		}
		var data struct {
			Streams []struct {
				Name    string `json:"name"`
				Indices []struct {
					Name string `json:"index_name"`
				} `json:"indices"`
			} `json:"data_streams"`
		}
		e = c.request(ctx, "GET", "/_data_stream/"+stream, nil, &data)
		if status(e, 404) {
			e = c.request(ctx, "PUT", "/_data_stream/"+stream, nil, nil)
			if e == nil || status(e, 400) { // Read back creation, including races.
				e = c.request(ctx, "GET", "/_data_stream/"+stream, nil, &data)
			}
		}
		if e != nil {
			return e
		}
		if len(data.Streams) != 1 || data.Streams[0].Name != stream || len(data.Streams[0].Indices) == 0 {
			return fmt.Errorf("ES_NODE_LOG_STREAM_INVALID")
		}
		for _, index := range data.Streams[0].Indices {
			if !strings.HasPrefix(index.Name, ".ds-"+stream+"-") || strings.ContainsAny(index.Name, "/?#%\\\r\n") {
				return fmt.Errorf("ES_NODE_LOG_STREAM_INVALID")
			}
			var settings map[string]struct {
				Settings map[string]any `json:"settings"`
			}
			if e = c.request(ctx, "GET", "/"+index.Name+"/_settings?flat_settings=true", nil, &settings); e != nil {
				return e
			}
			if !ownLifecycle(setting(settings[index.Name].Settings, "index.lifecycle.name")) {
				return fmt.Errorf("ES_NODE_LOG_POLICY_INVALID")
			}
		}
	}
	return nil
}

func setting(settings map[string]any, key string) string {
	if value, ok := settings[key].(string); ok {
		return value
	}
	parts := strings.SplitN(key, ".", 2)
	if len(parts) == 2 {
		if nested, ok := settings[parts[0]].(map[string]any); ok {
			return setting(nested, parts[1])
		}
	}
	return ""
}

// NodeLogTemplate mirrors §11.2 and the existing raw JSON contract. Filebeat
// metadata has explicit mappings too; dynamic fields never grant new privileges.
func NodeLogTemplate(stream string) map[string]any {
	if !slices.Contains([]string{"cdn-access", "cdn-stream-access", "cdn-waf"}, stream) {
		panic("invalid fixed node log stream")
	}
	props := map[string]any{"@timestamp": map[string]any{"type": "date"}, "client_ip": map[string]any{"type": "ip"}}
	for _, name := range []string{"request_id", "config_version", "worker_pid", "host", "scheme", "method", "uri", "uri_path", "args", "http_version", "upstream_addr", "upstream_status", "upstream_response_time", "upstream_bytes_received", "cache_status", "country", "province", "city", "isp", "tls_protocol", "tls_cipher", "tls_fingerprint", "referer", "user_agent", "blocked_by", "action", "module", "library_id", "rule_id", "attack_type", "location", "snippet", "protocol", "balance", "proxy_protocol", "req_body"} {
		props[name] = map[string]any{"type": "keyword"}
	}
	for _, name := range []string{"node_id", "l2_node_id", "site_id", "stream_id", "user_id", "user_package_id", "server_port", "status", "body_bytes_sent", "bytes_sent", "request_length", "asn", "bytes_received", "bytes_in", "bytes_out", "upstream_bytes_sent", "connections"} {
		props[name] = map[string]any{"type": "long"}
	}
	for _, name := range []string{"request_time", "session_time"} {
		props[name] = map[string]any{"type": "double"}
	}
	for _, name := range []string{"req_headers", "resp_headers", "agent", "ecs", "input", "fields", "log"} {
		props[name] = map[string]any{"type": "flattened"}
	}
	maps.Copy(props, nodeLogFieldsV2())
	return map[string]any{"index_patterns": []string{stream}, "data_stream": map[string]any{}, "priority": 500, "_meta": map[string]any{"cdn_go_schema_version": nodeLogSchema}, "template": map[string]any{"settings": map[string]any{"index.lifecycle.name": policy, "number_of_shards": 1, "number_of_replicas": 0}, "mappings": map[string]any{"dynamic": "strict", "properties": props}}}
}
