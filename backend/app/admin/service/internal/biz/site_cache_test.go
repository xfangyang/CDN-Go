package biz

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// §9.9 缓存设置 / R-SITE-06 / M6-slice S5: whole site, directory, suffix, TTL, ignore args.
func TestS5NormalizeSiteCache(t *testing.T) {
	none, err := NormalizeSiteCache(nil)
	require.NoError(t, err)
	require.Empty(t, none, "no implicit default TTL")

	rules, err := NormalizeSiteCache([]*pb.SiteCacheRule{
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_DIRECTORY, Value: " /static/ ", TtlSeconds: 3600, IgnoreQuery: true},
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_SUFFIX, Value: "JPG", TtlSeconds: 86400, Bypass: []*pb.SiteCacheBypass{
			{Field: pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_ARG, Name: "nocache", Pattern: "^1$"}}},
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, TtlSeconds: 60},
	})
	require.NoError(t, err)
	require.Equal(t, []configbundle.CacheRule{
		{Scope: "DIRECTORY", Value: "/static/", TTLSeconds: 3600, IgnoreQuery: true, Bypass: []configbundle.CacheBypass{}},
		{Scope: "SUFFIX", Value: ".jpg", TTLSeconds: 86400, Bypass: []configbundle.CacheBypass{{Field: "ARG", Name: "nocache", Pattern: "^1$"}}},
		{Scope: "ALL", TTLSeconds: 60, Bypass: []configbundle.CacheBypass{}},
	}, rules, "order is kept: first match wins")
	require.Equal(t, rules, func() []configbundle.CacheRule {
		back, err := NormalizeSiteCache(SiteCacheDTO(rules))
		require.NoError(t, err)
		return back
	}(), "DTO round trip")

	bad := []*pb.SiteCacheRule{
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_UNSPECIFIED, TtlSeconds: 60},
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL},                                    // TTL 0
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, TtlSeconds: SiteCacheMaxTTL + 1},   // too long
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, Value: "/x", TtlSeconds: 60},       // ALL has no value
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_DIRECTORY, Value: "/x", TtlSeconds: 60}, // no trailing slash
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_SUFFIX, Value: ".j/pg", TtlSeconds: 60}, // path in suffix
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_PATH, Value: "/a?b=1", TtlSeconds: 60},  // query in path
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, TtlSeconds: 60, Bypass: []*pb.SiteCacheBypass{
			{Field: pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_VARIABLE, Name: "server_addr", Pattern: "x"}}}, // not allowed variable
		{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, TtlSeconds: 60, Bypass: []*pb.SiteCacheBypass{
			{Field: pb.SiteCacheBypassField_SITE_CACHE_BYPASS_FIELD_URI, Pattern: "(?i)x"}}}, // engine-specific regex
	}
	for i, rule := range bad {
		_, err := NormalizeSiteCache([]*pb.SiteCacheRule{rule})
		require.Error(t, err, i)
		require.Equal(t, "SITE_INVALID_CACHE_RULE", kerrors.Reason(err), i)
	}
	_, err = NormalizeSiteCache(make([]*pb.SiteCacheRule, SiteCacheRuleLimit+1))
	require.Error(t, err)
}
