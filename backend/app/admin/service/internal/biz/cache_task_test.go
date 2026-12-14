package biz

import (
	"testing"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// R-CACHE-01: empty input is refused and every line must be a complete URL.
func TestM608_R_CACHE_01_ParseCacheTargets(t *testing.T) {
	_, err := ParseCacheTargets(CachePurgeURL, []string{"\n  \n"})
	require.Equal(t, "CACHE_TASK_EMPTY", kerrors.Reason(err))

	got, err := ParseCacheTargets(CachePurgeURL, []string{"https://WWW.Example.COM/a.js?v=1\n\nhttp://example.com\nhttps://www.example.com/a.js?v=1"})
	require.NoError(t, err)
	require.Equal(t, []CacheTarget{
		{Line: 1, URL: "https://www.example.com/a.js?v=1", Host: "www.example.com"},
		{Line: 3, URL: "http://example.com/", Host: "example.com"},
	}, got)

	for _, bad := range []string{"www.example.com/a.js", "ftp://example.com/", "https://user@example.com/", "https://*.example.com/", "https://192.0.2.1/", "https:///a"} {
		_, err = ParseCacheTargets(CachePurgeURL, []string{"https://ok.example.com/\n" + bad})
		require.Equal(t, "CACHE_TASK_INVALID_URL", kerrors.Reason(err), bad)
		require.Contains(t, err.Error(), "第 2 行")
	}

	_, err = ParseCacheTargets(CachePurgeDir, []string{"https://example.com/static/a.js"})
	require.Equal(t, "CACHE_TASK_INVALID_URL", kerrors.Reason(err), "a directory must end in /")
	dirs, err := ParseCacheTargets(CachePurgeDir, []string{"https://example.com/static/"})
	require.NoError(t, err)
	require.Equal(t, "https://example.com/static/", dirs[0].URL)

	_, err = ParseCacheTargets("FLUSH_ALL", []string{"https://example.com/"})
	require.Equal(t, "CACHE_TASK_INVALID_TYPE", kerrors.Reason(err))
}

func TestM608_R_CACHE_01_MatchSiteDomain(t *testing.T) {
	require.True(t, MatchSiteDomain("example.com", "example.com"))
	require.True(t, MatchSiteDomain("*.example.com", "img.example.com"))
	require.False(t, MatchSiteDomain("*.example.com", "a.b.example.com"))
	require.False(t, MatchSiteDomain("*.example.com", "example.com"))
	require.False(t, MatchSiteDomain("example.com", "www.example.com"))
}

// R-CACHE-02: each type has its own daily limit field.
func TestM608_R_CACHE_02_QuotaFields(t *testing.T) {
	require.Equal(t, "site.daily_refresh_urls", CacheQuotaField(CachePurgeURL))
	require.Equal(t, "site.daily_refresh_directories", CacheQuotaField(CachePurgeDir))
	require.Equal(t, "site.daily_preheat", CacheQuotaField(CachePreloadURL))
	require.Equal(t, "", CacheQuotaField("OTHER"))
	require.Contains(t, CacheTaskError("QUOTA_EXCEEDED", int64(3)).Error(), "今日剩余 3 次")
}
