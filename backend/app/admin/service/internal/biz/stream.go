package biz

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// 四层转发 rules. / §8.11, §9.15, R-STREAM-01～04

const (
	// MaxStreamListens caps one rule's listening ports.
	MaxStreamListens = 100
	// MaxStreamOrigins caps one rule's origins.
	MaxStreamOrigins = 100
	// MaxStreamBatchLines caps one 批量添加 request.
	MaxStreamBatchLines = 100
	// DefaultStreamACLRules is the resource default for 单个 ACL 组规则数上限. / §9.16.3
	DefaultStreamACLRules = 100
)

func StreamError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("STREAM_"+reason, "转发不存在")
	case "CONFLICT_REVISION":
		return kerrors.Conflict("STREAM_"+reason, "转发已被修改，请刷新后重试")
	case "PORT_TAKEN":
		return kerrors.Conflict("STREAM_"+reason, "监听端口已被其他转发使用")
	case "PORT_USED_BY_SITE":
		return kerrors.Conflict("STREAM_"+reason, "TCP 监听端口已被网站使用")
	case "PORT_NOT_ALLOWED":
		return kerrors.BadRequest("STREAM_"+reason, "监听端口不在允许范围内，或已被禁用")
	case "QUOTA_EXCEEDED":
		return kerrors.Forbidden("STREAM_"+reason, "套餐的四层端口数已达上限")
	case "INVALID_LISTEN":
		return kerrors.BadRequest("STREAM_"+reason, "监听端口格式为 88、88/tcp 或 88/udp，多个用空格分隔")
	case "INVALID_ORIGIN":
		return kerrors.BadRequest("STREAM_"+reason, "源站只支持 IPv4 地址，端口 1～65535，权重 1～100")
	case "INVALID_ACL":
		return kerrors.BadRequest("STREAM_"+reason, "ACL 规则须为 IPv4 地址或网段，动作为允许或拒绝")
	case "GROUP_NOT_FOUND":
		return kerrors.NotFound("STREAM_"+reason, "分组不存在")
	case "GROUP_TAKEN":
		return kerrors.Conflict("STREAM_"+reason, "已有同名分组")
	case "INVALID_GROUP":
		return kerrors.BadRequest("STREAM_"+reason, "分组名称不能为空，且不超过 64 个字符")
	case "INVALID_BATCH":
		return kerrors.BadRequest("STREAM_"+reason, "批量添加格式为 监听端口|IP|回源端口，每行一个转发，最多 100 行")
	case "BATCH_SKIPPED":
		return kerrors.BadRequest("STREAM_"+reason, "前面的行失败，此行未处理")
	default:
		return kerrors.BadRequest("STREAM_"+reason, "转发参数无效")
	}
}

// StreamListen is one normalised listening port.
type StreamListen struct {
	Port     int
	Protocol string
}

// ParseStreamListens reads "88 88/tcp 99/udp". A bare port uses the default
// protocol (TCP unless the owner's 默认设置 says otherwise). / §9.15
func ParseStreamListens(text, defaultProtocol string) ([]StreamListen, error) {
	if defaultProtocol != "UDP" {
		defaultProtocol = "TCP"
	}
	var out []StreamListen
	for _, item := range strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' }) {
		raw, proto, hasProto := strings.Cut(item, "/")
		protocol := defaultProtocol
		if hasProto {
			protocol = strings.ToUpper(proto)
			if protocol != "TCP" && protocol != "UDP" {
				return nil, StreamError("INVALID_LISTEN")
			}
		}
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != raw {
			return nil, StreamError("INVALID_LISTEN")
		}
		l := StreamListen{Port: port, Protocol: protocol}
		if slices.Contains(out, l) {
			return nil, StreamError("INVALID_LISTEN")
		}
		out = append(out, l)
	}
	if len(out) == 0 || len(out) > MaxStreamListens {
		return nil, StreamError("INVALID_LISTEN")
	}
	slices.SortFunc(out, func(a, b StreamListen) int {
		if a.Port != b.Port {
			return a.Port - b.Port
		}
		return strings.Compare(a.Protocol, b.Protocol)
	})
	return out, nil
}

// FormatStreamListens is the canonical text form, e.g. "88/tcp 99/udp".
func FormatStreamListens(listens []StreamListen) string {
	parts := make([]string, 0, len(listens))
	for _, l := range listens {
		parts = append(parts, strconv.Itoa(l.Port)+"/"+strings.ToLower(l.Protocol))
	}
	return strings.Join(parts, " ")
}

// StreamOrigin is one IP origin.
type StreamOrigin struct {
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Weight int    `json:"weight"`
}

// StreamOriginIP accepts the same IPv4 addresses as site origins: global
// unicast, not loopback or link-local. / §9.15 源站只支持 IP
func StreamOriginIP(raw string) (string, bool) {
	ip, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return "", false
	}
	return ip.String(), true
}

// NormalizeStreamOrigins checks every origin; weight 0 means 1. Duplicate
// ip:port pairs are rejected.
func NormalizeStreamOrigins(in []StreamOrigin) ([]StreamOrigin, error) {
	if len(in) == 0 || len(in) > MaxStreamOrigins {
		return nil, StreamError("INVALID_ORIGIN")
	}
	out := make([]StreamOrigin, 0, len(in))
	seen := map[string]bool{}
	for _, o := range in {
		ip, ok := StreamOriginIP(o.IP)
		if o.Weight == 0 {
			o.Weight = 1
		}
		key := ip + ":" + strconv.Itoa(o.Port)
		if !ok || o.Port < 1 || o.Port > 65535 || o.Weight < 1 || o.Weight > 100 || seen[key] {
			return nil, StreamError("INVALID_ORIGIN")
		}
		seen[key] = true
		out = append(out, StreamOrigin{IP: ip, Port: o.Port, Weight: o.Weight})
	}
	return out, nil
}

// StreamACLRule is matched in order; unmatched clients are allowed.
type StreamACLRule struct {
	CIDR   string `json:"cidr"`
	Action string `json:"action"`
}

// NormalizeStreamACL accepts IPv4 addresses or prefixes, written canonically.
func NormalizeStreamACL(in []StreamACLRule, limit int) ([]StreamACLRule, error) {
	if len(in) > limit {
		return nil, StreamError("INVALID_ACL")
	}
	out := make([]StreamACLRule, 0, len(in))
	for _, r := range in {
		raw := strings.TrimSpace(r.CIDR)
		var prefix netip.Prefix
		var err error
		if strings.Contains(raw, "/") {
			prefix, err = netip.ParsePrefix(raw)
		} else {
			var ip netip.Addr
			ip, err = netip.ParseAddr(raw)
			prefix = netip.PrefixFrom(ip, 32)
		}
		if err != nil || !prefix.Addr().Is4() || (r.Action != "ALLOW" && r.Action != "DENY") {
			return nil, StreamError("INVALID_ACL")
		}
		prefix = prefix.Masked()
		text := prefix.String()
		if prefix.Bits() == 32 {
			text = prefix.Addr().String()
		}
		out = append(out, StreamACLRule{CIDR: text, Action: r.Action})
	}
	return out, nil
}

// StreamDefaults is the owner's 默认设置 for new rules. / §9.15
type StreamDefaults struct {
	Protocol      string
	Balance       string
	ProxyProtocol bool
}

// DefaultStreamDefaults applies before the owner saves anything.
func DefaultStreamDefaults() StreamDefaults {
	return StreamDefaults{Protocol: "TCP", Balance: "ROUND_ROBIN"}
}

// StreamBatchLine is one parsed "监听端口|IP|回源端口" line, e.g.
// "88/tcp 99/udp|1.2.3.4|8080". IP may list several addresses separated by
// commas or spaces. Values are checked again by Create.
type StreamBatchLine struct {
	Line   uint32
	Listen string
	IPs    []string
	Port   int
	Err    error
}

// ParseStreamBatch reads one rule per line; blank lines and "#" comments are skipped.
func ParseStreamBatch(text string) ([]StreamBatchLine, error) {
	var out []StreamBatchLine
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		item := StreamBatchLine{Line: uint32(i + 1)}
		fields := strings.Split(line, "|")
		if len(fields) != 3 {
			item.Err = StreamError("INVALID_BATCH")
			out = append(out, item)
			continue
		}
		item.Listen = strings.TrimSpace(fields[0])
		item.IPs = splitList(fields[1])
		port, err := strconv.Atoi(strings.TrimSpace(fields[2]))
		if err != nil || port < 1 || port > 65535 || item.Listen == "" || len(item.IPs) == 0 {
			item.Err = StreamError("INVALID_BATCH")
		}
		item.Port = port
		out = append(out, item)
	}
	if len(out) == 0 || len(out) > MaxStreamBatchLines {
		return nil, StreamError("INVALID_BATCH")
	}
	return out, nil
}

// StreamPortsOver counts listening ports against stream_port_limit; each
// rule has at least one, so the rule count is bounded too. 0 means unlimited. / R-STREAM-02
func StreamPortsOver(used uint64, limit uint32) bool { return limit > 0 && used > uint64(limit) }
