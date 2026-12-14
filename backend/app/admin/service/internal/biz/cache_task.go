package biz

import (
	"fmt"
	"net/url"
	"strings"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// Cache task types; they double as agent node task types. / §8.9
const (
	CachePurgeURL   = "PURGE_URL"
	CachePurgeDir   = "PURGE_DIR"
	CachePreloadURL = "PRELOAD_URL"
)

// MaxCacheTaskTargets bounds one submission so a node task payload stays small.
const MaxCacheTaskTargets = 1000

// CacheQuotaField maps a task type to its daily resource limit. / R-CACHE-02
func CacheQuotaField(kind string) string {
	switch kind {
	case CachePurgeURL:
		return "site.daily_refresh_urls"
	case CachePurgeDir:
		return "site.daily_refresh_directories"
	case CachePreloadURL:
		return "site.daily_preheat"
	}
	return ""
}

// CacheTaskError maps purge/preload failures to stable reasons.
func CacheTaskError(reason string, args ...any) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("CACHE_TASK_"+reason, "操作记录不存在")
	case "QUOTA_EXCEEDED":
		return kerrors.Forbidden("CACHE_TASK_"+reason, fmt.Sprintf("超过今日次数上限，今日剩余 %d 次", args...))
	case "DOMAIN_NOT_OWNED":
		return kerrors.BadRequest("CACHE_TASK_"+reason, fmt.Sprintf("第 %d 行的域名不属于你的网站", args...))
	case "INVALID_URL":
		return kerrors.BadRequest("CACHE_TASK_"+reason, fmt.Sprintf("第 %d 行不是完整的 URL", args...))
	case "EMPTY":
		return kerrors.BadRequest("CACHE_TASK_"+reason, "请至少填写一个 URL")
	case "TOO_MANY":
		return kerrors.BadRequest("CACHE_TASK_"+reason, fmt.Sprintf("一次最多提交 %d 行", MaxCacheTaskTargets))
	case "NO_NODES":
		return kerrors.BadRequest("CACHE_TASK_"+reason, "这些网站当前没有可下发的启用节点")
	default:
		return kerrors.BadRequest("CACHE_TASK_"+reason, "刷新预热参数无效")
	}
}

// CacheTarget is one validated purge/preload line.
type CacheTarget struct {
	Line int
	URL  string // normalised: lower-case scheme and host, path kept as typed
	Host string
}

// ParseCacheTargets splits the text box into lines, ignoring blanks, and
// requires each to be a complete http(s) URL. A directory purge needs a path
// ending in "/". / R-CACHE-01
func ParseCacheTargets(kind string, lines []string) ([]CacheTarget, error) {
	if CacheQuotaField(kind) == "" {
		return nil, CacheTaskError("INVALID_TYPE")
	}
	var out []CacheTarget
	seen := map[string]bool{}
	n := 0
	for _, chunk := range lines {
		for _, raw := range strings.Split(chunk, "\n") {
			n++
			s := strings.TrimSpace(raw)
			if s == "" {
				continue
			}
			u, err := url.Parse(s)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
				return nil, CacheTaskError("INVALID_URL", n)
			}
			host := strings.ToLower(u.Hostname())
			d, err := NormalizeSiteDomain(host)
			if err != nil || d.IsWildcard {
				return nil, CacheTaskError("INVALID_URL", n)
			}
			if u.Path == "" {
				u.Path = "/"
			}
			if kind == CachePurgeDir && (!strings.HasSuffix(u.Path, "/") || u.RawQuery != "") {
				return nil, CacheTaskError("INVALID_URL", n)
			}
			u.Scheme = strings.ToLower(u.Scheme)
			u.Host = d.Domain
			if p := u.Port(); p != "" {
				u.Host = d.Domain + ":" + p
			}
			normal := u.String()
			if seen[normal] {
				continue
			}
			seen[normal] = true
			out = append(out, CacheTarget{Line: n, URL: normal, Host: d.Domain})
			if len(out) > MaxCacheTaskTargets {
				return nil, CacheTaskError("TOO_MANY")
			}
		}
	}
	if len(out) == 0 {
		return nil, CacheTaskError("EMPTY")
	}
	return out, nil
}

// MatchSiteDomain reports whether host is covered by a site domain, including
// a leftmost single-label wildcard.
func MatchSiteDomain(domain, host string) bool {
	if domain == host {
		return true
	}
	if rest, ok := strings.CutPrefix(domain, "*."); ok {
		label, parent, found := strings.Cut(host, ".")
		return found && label != "" && parent == rest
	}
	return false
}

// CacheTaskPayload is what a node receives for one cache task.
type CacheTaskPayload struct {
	CacheTaskID uint64   `json:"cache_task_id"`
	URLs        []string `json:"urls"`
}
