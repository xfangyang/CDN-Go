// Package resourcelimit defines U-047 resolution; consuming quotas are implemented in M5–M8.
package resourcelimit

import (
	"cdn-go/pkg/configvalue"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Range struct{ First, Last int }

func Ranges(raw json.RawMessage) ([]Range, error) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil || list == nil {
		return nil, configvalue.ErrInvalid
	}
	out := []Range{}
	for _, v := range list {
		if n, e := configvalue.Number(v, 1, 65535); e == nil {
			out = append(out, Range{int(n), int(n)})
			continue
		}
		var s string
		if json.Unmarshal(v, &s) != nil {
			return nil, configvalue.ErrInvalid
		}
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return nil, configvalue.ErrInvalid
		}
		a, e := configvalue.Number([]byte(parts[0]), 1, 65535)
		b, eb := configvalue.Number([]byte(parts[1]), 1, 65535)
		if e != nil || eb != nil || a > b {
			return nil, configvalue.ErrInvalid
		}
		out = append(out, Range{int(a), int(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].First < out[j].First })
	merged := []Range{}
	for _, v := range out {
		if len(merged) > 0 && v.First <= merged[len(merged)-1].Last+1 {
			merged[len(merged)-1].Last = max(merged[len(merged)-1].Last, v.Last)
		} else {
			merged = append(merged, v)
		}
	}
	return merged, nil
}
func rangeCheck(b json.RawMessage) error { _, e := Ranges(b); return e }
func portsCheck(b json.RawMessage) error {
	var ports []json.RawMessage
	if json.Unmarshal(b, &ports) != nil || len(ports) == 0 {
		return configvalue.ErrInvalid
	}
	seen := map[int64]bool{}
	for _, v := range ports {
		n, e := configvalue.Number(v, 1, 65535)
		if e != nil || seen[n] {
			return configvalue.ErrInvalid
		}
		seen[n] = true
	}
	return nil
}
func number(path string, max, def int64) configvalue.Field {
	return configvalue.Field{Path: path, Kind: "integer", Min: 0, Max: max, Default: configvalue.Raw(def)}
}

var Fields = func() configvalue.Schema {
	f := configvalue.Schema{}
	for _, kind := range []string{"dns_api", "certificate", "cc_matcher", "cc_filter", "cc_rule"} {
		f = append(f, number("site.related."+kind+".minimum", 1000000, 10), number("site.related."+kind+".multiplier", 1000, 2))
	}
	for _, v := range []struct {
		p        string
		max, def int64
	}{
		{"site.blacklist_ips", 1000000, 10000}, {"site.whitelist_ips", 1000000, 10000}, {"site.daily_refresh_urls", 10000000, 10000}, {"site.daily_refresh_directories", 10000000, 1000}, {"site.daily_preheat", 10000000, 1000}, {"site.daily_unlock_operations", 1000000, 1000}, {"site.ips_per_unlock", 1000000, 100}, {"site.cc_group_rules", 10000, 100}, {"site.daily_log_downloads", 10000, 10}, {"stream.acl_groups.minimum", 1000000, 10}, {"stream.acl_groups.multiplier", 1000, 2}, {"stream.acl_group_rules", 10000, 100}} {
		f = append(f, number(v.p, v.max, v.def))
	}
	f = append(f, configvalue.Field{Path: "site.max_domains", Kind: "integer", Min: 1, Max: 10000, Default: configvalue.Raw(100)}, configvalue.Field{Path: "site.log_retention_hours", Kind: "integer", Min: 1, Max: 720, Default: configvalue.Raw(24)}, configvalue.Field{Path: "site.default_ports", Kind: "ports", Default: configvalue.Raw([]int{80}), Validate: portsCheck})
	for _, v := range []struct {
		p   string
		def any
	}{{"stream.forbidden_ports", []int{80, 443}}, {"common.forbidden_ports", []int{}}, {"common.allowed_ports", []string{"1-65535"}}} {
		f = append(f, configvalue.Field{Path: v.p, Kind: "ranges", Default: configvalue.Raw(v.def), Validate: rangeCheck})
	}
	return f
}()

func Resolve(layers ...map[string]json.RawMessage) (map[string]json.RawMessage, map[string]int, error) {
	values, sources, e := Fields.Resolve(layers...)
	if e != nil {
		return nil, nil, e
	}
	flat, e := Fields.Flatten(values)
	if e != nil {
		return nil, nil, e
	}
	for _, f := range Fields {
		if f.Kind != "ranges" {
			continue
		}
		ranges, e := Ranges(flat[f.Path])
		if e != nil {
			return nil, nil, e
		}
		tokens := []any{}
		for _, r := range ranges {
			if r.First == r.Last {
				tokens = append(tokens, r.First)
			} else {
				tokens = append(tokens, fmt.Sprintf("%d-%d", r.First, r.Last))
			}
		}
		flat[f.Path] = configvalue.Raw(tokens)
	}
	return configvalue.Expand(flat), sources, nil
}

// RelatedCap uses actual non-deleted resource counts, including disabled records. / U-047.
func RelatedCap(minimum, multiplier, base uint64) (uint64, error) {
	if multiplier != 0 && base > math.MaxUint64/multiplier {
		return 0, configvalue.ErrInvalid
	}
	return max(minimum, multiplier*base), nil
}

// SharedCap receives already resolved regional caps; callers include any stricter package cap. / U-047.
func SharedCap(global uint64, regional ...uint64) uint64 {
	if len(regional) == 0 {
		return global
	}
	v := regional[0]
	for _, n := range regional[1:] {
		v = min(v, n)
	}
	return v
}
func PortAllowed(port int, stream bool, values map[string]json.RawMessage) (bool, error) {
	flat, e := Fields.Flatten(values)
	if e != nil || port < 1 || port > 65535 {
		return false, configvalue.ErrInvalid
	}
	has := func(key string) (bool, error) {
		ranges, e := Ranges(flat[key])
		if e != nil {
			return false, e
		}
		for _, r := range ranges {
			if port >= r.First && port <= r.Last {
				return true, nil
			}
		}
		return false, nil
	}
	for _, key := range []string{"common.forbidden_ports", "stream.forbidden_ports"} {
		if key == "stream.forbidden_ports" && !stream {
			continue
		}
		v, e := has(key)
		if e != nil || v {
			return false, e
		}
	}
	return has("common.allowed_ports")
}
func DayKey(user uint64, operation string, at time.Time) string {
	return strconv.FormatUint(user, 10) + ":" + operation + ":" + at.UTC().Format("2006-01-02")
}
func UniqueTargets(targets []string) int {
	set := map[string]bool{}
	for _, t := range targets {
		set[t] = true
	}
	return len(set)
}
func UniqueIPs(addresses []string) (int, error) {
	set := map[netip.Addr]bool{}
	for _, s := range addresses {
		ip, e := netip.ParseAddr(s)
		if e != nil {
			return 0, configvalue.ErrInvalid
		}
		set[ip.Unmap()] = true
	}
	return len(set), nil
}
func RetentionDeadline(accepted time.Time, hours int) (time.Time, error) {
	if hours < 1 || hours > 720 {
		return time.Time{}, configvalue.ErrInvalid
	}
	return accepted.Add(time.Duration(hours) * time.Hour), nil
}
