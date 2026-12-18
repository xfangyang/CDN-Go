package biz

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// Ban limits and defaults. / §9.12, M7-07
const (
	// MaxBanEvents bounds one report from a node.
	MaxBanEvents = 500
	// MaxBanSeconds is the longest ban a node may report (30 days).
	MaxBanSeconds = 2_592_000
	// BanHistoryDays is how long ended bans stay for the 历史拉黑 view.
	BanHistoryDays = 30
	// MaxUnblockIPs bounds the addresses one node task carries.
	MaxUnblockIPs = 1000
	// MaxBanPage is the largest page of the ban list (the export takes the biggest).
	MaxBanPage = 1000
	// BanStatsDays bounds the statistics range.
	BanStatsDays = 30
)

// Ban reasons stored with a ban.
const (
	BanReasonCC  = "CC"
	BanReasonWAF = "WAF"
	// WAFBanRulePrefix starts the rule reference of an automatic WAF ban (edge/lua/cdn/waf/ban.lua).
	WAFBanRulePrefix   = "waf:"
	BanReasonACLManual = "ACL_MANUAL"
)

// BanError maps ban failures to stable reasons.
func BanError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("BAN_"+reason, "没有找到当前的拉黑记录")
	case "SITE_NOT_FOUND":
		return kerrors.NotFound("BAN_"+reason, "网站不存在")
	case "INVALID_IP":
		return kerrors.BadRequest("BAN_"+reason, "IP 地址格式不正确")
	case "INVALID_KIND":
		return kerrors.BadRequest("BAN_"+reason, "请选择解封 IP 或解封整站")
	default:
		return kerrors.BadRequest("BAN_"+reason, "拉黑参数无效")
	}
}

// BanNetwork is the address a ban covers: the IPv4 address, or the /64 an IPv6 client rotates
// inside. It is the rule the node's firewall uses, so a lifted ban matches the banned one.
func BanNetwork(ip string) (string, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" {
		return "", BanError("INVALID_IP")
	}
	if addr.Is4() || addr.Is4In6() {
		return addr.Unmap().String(), nil
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return "", BanError("INVALID_IP")
	}
	return prefix.String(), nil
}

// BanInput is one validated ban report.
type BanInput struct {
	SiteID   uint64
	IP       string
	Network  string
	Reason   string
	RuleRef  string
	Seconds  int64
	BannedAt time.Time
}

// NormalizeBanEvent checks one event of a node report. The network is worked out from the
// address, never taken from the node; a time in the future is moved to `now`, so a skewed node
// clock cannot make a ban last longer than it was meant to. A report that is not valid is
// skipped without failing the others. / §9.12
func NormalizeBanEvent(e *agentpb.BanEvent, now time.Time) (BanInput, bool) {
	if e == nil || e.Seconds < 1 || e.Seconds > MaxBanSeconds || len(e.RuleRef) > 64 {
		return BanInput{}, false
	}
	addr, err := netip.ParseAddr(e.Ip)
	if err != nil || addr.Zone() != "" {
		return BanInput{}, false
	}
	network, err := BanNetwork(e.Ip)
	if err != nil {
		return BanInput{}, false
	}
	out := BanInput{IP: addr.Unmap().String(), Network: network, Seconds: int64(e.Seconds), RuleRef: e.RuleRef}
	switch e.Reason {
	case "", BanReasonCC:
		out.Reason = BanReasonCC
		// The node does not name a reason: the automatic ban of the WAF carries its own rule reference. / M7-09
		if e.Reason == "" && strings.HasPrefix(e.RuleRef, WAFBanRulePrefix) {
			out.Reason = BanReasonWAF
		}
	case BanReasonWAF, BanReasonACLManual:
		out.Reason = e.Reason
	default:
		return BanInput{}, false
	}
	if e.Site != "" {
		id, err := strconv.ParseUint(e.Site, 10, 64)
		if err != nil || id == 0 {
			return BanInput{}, false
		}
		out.SiteID = id
	}
	out.BannedAt = time.Unix(e.BannedAt, 0).UTC()
	if e.BannedAt <= 0 || out.BannedAt.After(now) {
		out.BannedAt = now.UTC()
	}
	return out, true
}

// ExpiresAt is when a reported ban ends.
func (b BanInput) ExpiresAt() time.Time {
	return b.BannedAt.Add(time.Duration(b.Seconds) * time.Second)
}

// MergeNodeIDs adds a node to the sorted list of nodes that carry a ban.
func MergeNodeIDs(nodes []uint64, node uint64) []uint64 {
	if slices.Contains(nodes, node) {
		return nodes
	}
	out := append(slices.Clone(nodes), node)
	slices.Sort(out)
	return out
}

// BanState tells what a stored ban is at `now`. / 当前拉黑与历史拉黑
func BanState(unbannedAt *time.Time, expiresAt, now time.Time) string {
	switch {
	case unbannedAt != nil:
		return "LIFTED"
	case !expiresAt.After(now):
		return "EXPIRED"
	}
	return "ACTIVE"
}

// ChunkStrings splits a list into parts of at most n.
func ChunkStrings(list []string, n int) [][]string {
	var out [][]string
	for len(list) > 0 {
		k := min(n, len(list))
		out = append(out, list[:k])
		list = list[k:]
	}
	return out
}

// UnblockPayload is what a node receives for one unblock task.
type UnblockPayload struct {
	SiteID uint64   `json:"site_id"`
	IPs    []string `json:"ips"`
}

// UnblockNodeKey is the idempotency key of the node task for one node and part.
func UnblockNodeKey(task, node uint64, part int) string {
	return fmt.Sprintf("unblock:%d:%d:%d", task, node, part)
}

// BanDays counts bans per UTC day over the last `days` days (today included), every day present.
func BanDays(now time.Time, days int, times []time.Time) []struct {
	Date  string
	Count uint64
} {
	today := now.UTC().Truncate(24 * time.Hour)
	out := make([]struct {
		Date  string
		Count uint64
	}, days)
	index := map[string]int{}
	for i := range days {
		date := today.AddDate(0, 0, i-days+1).Format("2006-01-02")
		out[i].Date = date
		index[date] = i
	}
	for _, t := range times {
		if i, ok := index[t.UTC().Format("2006-01-02")]; ok {
			out[i].Count++
		}
	}
	return out
}

// BanStatsRange clamps the requested number of days.
func BanStatsRange(days uint32) int {
	switch {
	case days == 0:
		return 7
	case days > BanStatsDays:
		return BanStatsDays
	}
	return int(days)
}
