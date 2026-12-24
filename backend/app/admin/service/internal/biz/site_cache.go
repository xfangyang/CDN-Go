package biz

import (
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
)

// Limits for the cache tab (spec silent; chosen to keep a bundle small). / M6-slice S5
const (
	SiteCacheRuleLimit   = 100
	SiteCacheBypassLimit = 20
	SiteCacheMaxTTL      = 365 * 24 * 60 * 60
)

var siteCacheScopes = map[pb.SiteCacheScope]string{
	pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL: "ALL", pb.SiteCacheScope_SITE_CACHE_SCOPE_HOME: "HOME",
	pb.SiteCacheScope_SITE_CACHE_SCOPE_DIRECTORY: "DIRECTORY", pb.SiteCacheScope_SITE_CACHE_SCOPE_SUFFIX: "SUFFIX",
	pb.SiteCacheScope_SITE_CACHE_SCOPE_PATH: "PATH",
}

var siteCacheBypassFields = map[pb.SiteCacheBypassField]string{
	pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_REQUEST_URI: "REQUEST_URI", pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_URI: "URI",
	pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_IP: "IP", pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_PROTOCOL: "PROTOCOL",
	pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_HOST: "HOST", pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_ARG: "ARG",
	pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_VARIABLE: "VARIABLE",
}

// NormalizeSiteCache validates the cache tab with the same rules the signed
// bundle enforces, so a saved site never produces an invalid node config.
// Order is kept: first matching rule wins. Empty means nothing is cached;
// there is no implicit default TTL. / §9.9 缓存设置, R-SITE-06
func NormalizeSiteCache(in []*pb.SiteCacheRule) ([]configbundle.CacheRule, error) {
	if len(in) > SiteCacheRuleLimit {
		return nil, SiteError("INVALID_CACHE_RULE")
	}
	out := make([]configbundle.CacheRule, 0, len(in))
	for _, r := range in {
		scope, ok := siteCacheScopes[r.GetScope()]
		if r == nil || !ok || r.GetTtlSeconds() == 0 || r.GetTtlSeconds() > SiteCacheMaxTTL || len(r.GetBypass()) > SiteCacheBypassLimit {
			return nil, SiteError("INVALID_CACHE_RULE")
		}
		value := strings.TrimSpace(r.GetValue())
		if scope == "SUFFIX" {
			value = strings.ToLower(value)
			if value != "" && value[0] != '.' {
				value = "." + value
			}
		}
		rule := configbundle.CacheRule{Scope: scope, Value: value, TTLSeconds: r.GetTtlSeconds(),
			IgnoreQuery: r.GetIgnoreQuery(), Force: r.GetForce(), IgnoreVary: r.GetIgnoreVary(), Slice: r.GetSlice(), Bypass: []configbundle.CacheBypass{}}
		for _, b := range r.GetBypass() {
			field, ok := siteCacheBypassFields[b.GetField()]
			if b == nil || !ok {
				return nil, SiteError("INVALID_CACHE_RULE")
			}
			rule.Bypass = append(rule.Bypass, configbundle.CacheBypass{Field: field, Name: strings.TrimSpace(b.GetName()), Pattern: b.GetPattern()})
		}
		out = append(out, rule)
	}
	if (configbundle.CachePolicy{Rules: out}).Validate() != nil {
		return nil, SiteError("INVALID_CACHE_RULE")
	}
	return out, nil
}

// SiteCacheDTO converts stored rules back to the API shape.
func SiteCacheDTO(rules []configbundle.CacheRule) []*pb.SiteCacheRule {
	scopes, fields := map[string]pb.SiteCacheScope{}, map[string]pb.SiteCacheBypassField{}
	for k, v := range siteCacheScopes {
		scopes[v] = k
	}
	for k, v := range siteCacheBypassFields {
		fields[v] = k
	}
	out := make([]*pb.SiteCacheRule, 0, len(rules))
	for _, r := range rules {
		rule := &pb.SiteCacheRule{Scope: scopes[r.Scope], Value: r.Value, TtlSeconds: r.TTLSeconds, IgnoreQuery: r.IgnoreQuery, Force: r.Force, IgnoreVary: r.IgnoreVary, Slice: r.Slice}
		for _, b := range r.Bypass {
			rule.Bypass = append(rule.Bypass, &pb.SiteCacheBypass{Field: fields[b.Field], Name: b.Name, Pattern: b.Pattern})
		}
		out = append(out, rule)
	}
	return out
}
