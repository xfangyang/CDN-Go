package configbundle

import (
	"net/netip"
	"slices"
	"strconv"
)

// StreamCapability marks agents that render 四层转发 listeners. / M6-09
const StreamCapability = "stream-proxy-v1"

// StreamOrigin is one IPv4 origin of a forwarding rule. / §9.15
type StreamOrigin struct {
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Weight int    `json:"weight"`
}

// StreamACLRule is an nginx allow/deny line, matched in order.
type StreamACLRule struct {
	CIDR   string `json:"cidr"`
	Action string `json:"action"`
}

// StreamRuntimePolicy is the schema-2 stream: the Lua routing contract plus
// the fields Nginx renders. Only L1 nodes carry streams. / M6-09, R-STREAM-01
type StreamRuntimePolicy struct {
	StreamPolicy
	Origins        []StreamOrigin  `json:"origins"`
	Balance        string          `json:"balance"`
	ProxyProtocol  bool            `json:"proxy_protocol"`
	ConnLimitPerIP uint32          `json:"conn_limit_per_ip"`
	ACL            []StreamACLRule `json:"acl"`
}

const maxStreamOrigins, maxStreamACL = 100, 10000

func validStreamACL(r StreamACLRule) bool {
	if r.Action != "ALLOW" && r.Action != "DENY" {
		return false
	}
	if p, err := netip.ParsePrefix(r.CIDR); err == nil {
		return p.Addr().Is4() && p == p.Masked() && p.Bits() < 32 && p.String() == r.CIDR
	}
	a, err := netip.ParseAddr(r.CIDR)
	return err == nil && a.Is4() && a.String() == r.CIDR
}

// ParseV2Stream strictly decodes one schema-2 stream.
func ParseV2Stream(raw []byte) (StreamRuntimePolicy, error) {
	var v StreamRuntimePolicy
	if strict(raw, &v) != nil || v.Origins == nil || v.ACL == nil {
		return StreamRuntimePolicy{}, ErrInvalid
	}
	base, err := v.validate()
	if err != nil {
		return StreamRuntimePolicy{}, err
	}
	v.StreamPolicy = base
	if len(v.Origins) == 0 || len(v.Origins) > maxStreamOrigins || len(v.ACL) > maxStreamACL ||
		(v.Balance != "ROUND_ROBIN" && v.Balance != "HASH_CLIENT_IP") {
		return StreamRuntimePolicy{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, o := range v.Origins {
		key := o.IP + ":" + strconv.Itoa(o.Port)
		ip, e := netip.ParseAddr(o.IP)
		if e != nil || !validAddress(o.IP) || !ip.Is4() || o.Port < 1 || o.Port > 65535 || o.Weight < 1 || o.Weight > 100 || seen[key] {
			return StreamRuntimePolicy{}, ErrInvalid
		}
		seen[key] = true
	}
	if slices.ContainsFunc(v.ACL, func(r StreamACLRule) bool { return !validStreamACL(r) }) {
		return StreamRuntimePolicy{}, ErrInvalid
	}
	return v, nil
}
