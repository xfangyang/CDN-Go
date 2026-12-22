package esx

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Retention is how many days each kind of record is kept, from 系统配置 → 数据清理. Zero means
// the setting was never filled in: nothing is deleted. / M8-01, §11.2, U-036
type Retention struct {
	AccessLogDays   int // cdn-access and cdn-stream-access
	WAFLogDays      int // cdn-waf
	NodeMonitorDays int // cdn-node-metric and cdn-monitor-result
	MinuteStatsDays int // cdn-stat-minute
}

type retentionStream struct {
	name, template string
	build          func(policy string) map[string]any
}

type retentionClass struct {
	policy  string
	days    func(Retention) int
	streams []retentionStream
}

func logStream(name string) retentionStream {
	return retentionStream{name, name + "-m3-v1", func(p string) map[string]any {
		return withLifecycle(NodeLogTemplate(name), p)
	}}
}

func telemetryStream(name string) retentionStream {
	return retentionStream{name, name + "-m3-v1", func(p string) map[string]any { return withLifecycle(Template(name), p) }}
}

func withLifecycle(template map[string]any, policy string) map[string]any {
	template["template"].(map[string]any)["settings"].(map[string]any)["index.lifecycle.name"] = policy
	return template
}

var retentionClasses = []retentionClass{
	{"cdn-go-retention-access-v1", func(r Retention) int { return r.AccessLogDays },
		[]retentionStream{logStream("cdn-access"), logStream("cdn-stream-access")}},
	{"cdn-go-retention-waf-v1", func(r Retention) int { return r.WAFLogDays }, []retentionStream{logStream("cdn-waf")}},
	{"cdn-go-retention-monitor-v1", func(r Retention) int { return r.NodeMonitorDays },
		[]retentionStream{telemetryStream("cdn-node-metric"),
			{monitorStream, monitorTemplate, func(p string) map[string]any { return withLifecycle(monitorResultTemplate(), p) }}}},
	{"cdn-go-retention-stat-v1", func(r Retention) int { return r.MinuteStatsDays },
		[]retentionStream{telemetryStream("cdn-stat-minute")}},
}

// ownLifecycle reports whether a lifecycle policy is one this system manages.
func ownLifecycle(name string) bool {
	if name == policy || name == monitorPolicy {
		return true
	}
	return slices.ContainsFunc(retentionClasses, func(c retentionClass) bool { return c.policy == name })
}

// retentionPolicy rolls a stream over daily and, when days is set, deletes a day's index that
// many days after it was rolled over. Without days nothing is ever deleted.
func retentionPolicy(days int) map[string]any {
	phases := map[string]any{"hot": map[string]any{"actions": map[string]any{
		"rollover": map[string]any{"max_age": "1d", "max_primary_shard_size": "30gb"}}}}
	if days > 0 {
		phases["delete"] = map[string]any{"min_age": strconv.Itoa(days) + "d", "actions": map[string]any{"delete": map[string]any{}}}
	}
	return map[string]any{"policy": map[string]any{
		"_meta": map[string]any{"cdn_go_schema_version": 1, "retention_days": days}, "phases": phases}}
}

// SyncRetention makes the lifecycle of every existing stream match the settings. A class that
// was never configured is left as it is; one whose setting was cleared keeps everything again.
// Policies, templates and backing indices are read first and only differences are written.
func (c *Client) SyncRetention(ctx context.Context, settings Retention) error {
	if c == nil {
		return fmt.Errorf("ES_UNCONFIGURED")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, class := range retentionClasses {
		days := max(class.days(settings), 0)
		var existing map[string]struct {
			Policy struct {
				Meta   map[string]json.RawMessage `json:"_meta"`
				Phases map[string]json.RawMessage `json:"phases"`
			} `json:"policy"`
		}
		err := c.request(ctx, "GET", "/_ilm/policy/"+class.policy, nil, &existing)
		missing := status(err, 404)
		if err != nil && !missing {
			return err
		}
		if missing && days == 0 {
			continue
		}
		current := existing[class.policy].Policy
		_, deletes := current.Phases["delete"]
		if missing || deletes != (days > 0) || string(current.Meta["retention_days"]) != strconv.Itoa(days) {
			if err = c.request(ctx, "PUT", "/_ilm/policy/"+class.policy, retentionPolicy(days), nil); err != nil {
				return err
			}
		}
		for _, stream := range class.streams {
			if err = c.assignLifecycle(ctx, stream, class.policy); err != nil {
				return err
			}
		}
	}
	return nil
}

// assignLifecycle moves a stream's template and backing indices to a policy.
func (c *Client) assignLifecycle(ctx context.Context, stream retentionStream, target string) error {
	var templates struct {
		Templates []struct {
			Value struct {
				Template struct {
					Settings map[string]any `json:"settings"`
				} `json:"template"`
			} `json:"index_template"`
		} `json:"index_templates"`
	}
	err := c.request(ctx, "GET", "/_index_template/"+stream.template, nil, &templates)
	if status(err, 404) {
		return nil // The stream has not been created yet; the next pass finds it.
	}
	if err != nil {
		return err
	}
	if len(templates.Templates) != 1 {
		return fmt.Errorf("ES_TEMPLATE_INVALID")
	}
	if setting(templates.Templates[0].Value.Template.Settings, "index.lifecycle.name") != target {
		if err = c.request(ctx, "PUT", "/_index_template/"+stream.template, stream.build(target), nil); err != nil {
			return err
		}
	}
	var data struct {
		Streams []struct {
			Indices []struct {
				Name string `json:"index_name"`
			} `json:"indices"`
		} `json:"data_streams"`
	}
	if err = c.request(ctx, "GET", "/_data_stream/"+stream.name, nil, &data); status(err, 404) {
		return nil
	} else if err != nil {
		return err
	}
	for _, item := range data.Streams {
		for _, index := range item.Indices {
			if !strings.HasPrefix(index.Name, ".ds-"+stream.name+"-") || strings.ContainsAny(index.Name, "/?#%\\\r\n") {
				return fmt.Errorf("ES_BACKING_INDEX_INVALID")
			}
			var settings map[string]struct {
				Settings map[string]any `json:"settings"`
			}
			if err = c.request(ctx, "GET", "/"+index.Name+"/_settings?flat_settings=true", nil, &settings); err != nil {
				return err
			}
			if setting(settings[index.Name].Settings, "index.lifecycle.name") == target {
				continue
			}
			// Removing first makes the new policy start from its beginning; an index left in the
			// old policy's last step would never roll over.
			if err = c.request(ctx, "POST", "/"+index.Name+"/_ilm/remove", nil, nil); err != nil {
				return err
			}
			if err = c.request(ctx, "PUT", "/"+index.Name+"/_settings", map[string]any{"index.lifecycle.name": target}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// RetentionFromSettings reads the stored 数据清理 section. A missing or unusable value counts as
// not configured, so it can never delete anything.
func RetentionFromSettings(values map[string]any) Retention {
	days := func(key string) int {
		n, ok := values[key].(float64)
		if !ok || n < 1 || n > 36500 || n != float64(int(n)) {
			return 0
		}
		return int(n)
	}
	return Retention{AccessLogDays: days("accessLogDays"), WAFLogDays: days("wafLogDays"),
		NodeMonitorDays: days("nodeMonitorDays"), MinuteStatsDays: days("minuteStatsDays")}
}
