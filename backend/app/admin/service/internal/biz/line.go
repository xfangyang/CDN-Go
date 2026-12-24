package biz

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/netip"
	"slices"
	"strings"

	"cdn-go/pkg/dnsprovider"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// LineCodes is an internal policy catalogue, not verified provider entitlement. / U-058。
func LineCodes() []string {
	result := []string{"DEFAULT", "CN", "OVERSEAS", "CN_TELECOM", "CN_UNICOM", "CN_MOBILE", "CN_EDU"}
	for _, p := range strings.Fields("BEIJING TIANJIN HEBEI SHANXI NEIMENGGU LIAONING JILIN HEILONGJIANG SHANGHAI JIANGSU ZHEJIANG ANHUI FUJIAN JIANGXI SHANDONG HENAN HUBEI HUNAN GUANGDONG GUANGXI HAINAN CHONGQING SICHUAN GUIZHOU YUNNAN XIZANG SHAANXI GANSU QINGHAI NINGXIA XINJIANG") {
		result = append(result, "CN_"+p)
	}
	slices.Sort(result)
	return result
}

func LineError(reason string) error {
	switch reason {
	case "MEMBER_FROZEN":
		return kerrors.Conflict("LINE_"+reason, "节点成员受生命周期保护，请先启用节点再编辑")
	case "L2_NODE":
		return kerrors.Conflict("LINE_"+reason, "二级节点只给一级节点回源，不能加入线路")
	case "NOT_FOUND":
		return kerrors.NotFound("LINE_"+reason, "线路资源不存在")
	case "IN_USE", "CONFLICT_REVISION", "MEMBER_CONFLICT", "LABEL_EXISTS", "LIFECYCLE_BUSY":
		return kerrors.Conflict("LINE_"+reason, "线路被引用、已变更或成员存在冲突")
	case "REFERENCE_UNAVAILABLE":
		return kerrors.ServiceUnavailable("LINE_"+reason, "线路引用无法核实")
	default:
		return kerrors.BadRequest("LINE_"+reason, "线路配置无效，请核对成员、线路及权重")
	}
}

// ValidateFrozenLineChanges compares configuration, not transient availability or DTO IDs. / U-061。
func ValidateFrozenLineChanges(before, after []LineMember, frozen map[uint64]bool) error {
	keyed := func(rows []LineMember) map[string]LineMember {
		result := map[string]LineMember{}
		for _, m := range rows {
			if frozen[m.NodeID] {
				m.ID, m.Revision, m.Available = 0, 0, false
				result[m.DNSLine+":"+m.IPIdentity()] = m
			}
		}
		return result
	}
	a, b := keyed(before), keyed(after)
	if len(a) != len(b) {
		return LineError("MEMBER_FROZEN")
	}
	for k, m := range a {
		if other, exists := b[k]; !exists || m != other {
			return LineError("MEMBER_FROZEN")
		}
	}
	return nil
}

// ResolveLabel implements R-LINE-01. An empty label is generated, never derived from a node.
func ResolveLabel(raw string) (string, error) {
	label := strings.ToLower(strings.TrimSpace(raw))
	if label != "" {
		if !dnsLabelPattern.MatchString(label) {
			return "", LineError("INVALID_LABEL")
		}
		return label, nil
	}
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	var b strings.Builder
	for range 12 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String(), nil
}

type LineMember struct {
	ID, NodeID, NodeIPID, Revision uint64
	IP, DNSLine, Role              string
	Weight                         uint32
	BackupDefault, Enabled         bool
	Available                      bool // Computed by the inventory/monitor adapter, never trusted portal input.
}

func (m LineMember) IPIdentity() string { return fmt.Sprintf("%d:%d", m.NodeID, m.NodeIPID) }

// ValidateLineMembers enforces identity and U-059 independently of temporary availability.
func ValidateLineMembers(members []LineMember) error {
	seen, weights := map[string]bool{}, map[string]uint32{}
	for _, m := range members {
		ip, err := netip.ParseAddr(m.IP)
		if !ValidNodeID(m.NodeID) || m.NodeIPID != 0 && !ValidNodeID(m.NodeIPID) || err != nil || !ip.Is4() || ip.String() != m.IP ||
			!slices.Contains(LineCodes(), m.DNSLine) || !slices.Contains([]string{"PRIMARY", "BACKUP"}, m.Role) || m.Weight < 1 || m.Weight > 100 {
			return LineError("INVALID_MEMBER")
		}
		key := m.DNSLine + ":" + m.IPIdentity()
		if seen[key] {
			return LineError("MEMBER_CONFLICT")
		}
		seen[key] = true
		if m.Enabled && m.BackupDefault {
			if w, exists := weights[m.IPIdentity()]; exists && w != m.Weight {
				return LineError("FALLBACK_WEIGHT_CONFLICT")
			}
			weights[m.IPIdentity()] = m.Weight
		}
	}
	return nil
}

// SelectedLineIPs implements R-LINE-02/03 and U-059 without SQL/map-order priority.
func SelectedLineIPs(members []LineMember) (map[string][]LineMember, error) {
	if err := ValidateLineMembers(members); err != nil {
		return nil, err
	}
	primary := map[string]bool{}
	for _, m := range members {
		if m.Enabled && m.Available && m.Role == "PRIMARY" {
			primary[m.DNSLine] = true
		}
	}
	selected := map[string][]LineMember{}
	for _, m := range members {
		if m.Enabled && m.Available && (m.Role == "PRIMARY" || !primary[m.DNSLine]) {
			selected[m.DNSLine] = append(selected[m.DNSLine], m)
		}
	}
	if len(selected["DEFAULT"]) == 0 {
		seen := map[string]bool{}
		for _, m := range members {
			if m.Enabled && m.Available && m.BackupDefault && !seen[m.IPIdentity()] {
				seen[m.IPIdentity()] = true
				m.DNSLine = "DEFAULT"
				selected["DEFAULT"] = append(selected["DEFAULT"], m)
			}
		}
	}
	for line := range selected {
		slices.SortFunc(selected[line], func(a, b LineMember) int { return strings.Compare(a.IPIdentity(), b.IPIdentity()) })
	}
	return selected, nil
}

type LineTarget struct {
	RootDomainID uint64
	Zone         dnsprovider.Zone
	TTL          int64
	Capabilities dnsprovider.Capabilities
	Lines        []dnsprovider.Line
}

// ValidateLineTarget checks all configured members, including disabled ones. / R-LINE-04, U-060。
func ValidateLineTarget(members []LineMember, target LineTarget) error {
	if err := ValidateLineMembers(members); err != nil {
		return err
	}
	if !ValidNodeID(target.RootDomainID) || target.Zone.ID == "" || target.Zone.Name == "" || target.TTL < 1 {
		return LineError("INVALID_TARGET")
	}
	for _, m := range members {
		if !slices.ContainsFunc(target.Lines, func(l dnsprovider.Line) bool { return l.Code == m.DNSLine }) ||
			m.BackupDefault && !slices.ContainsFunc(target.Lines, func(l dnsprovider.Line) bool { return l.Code == "DEFAULT" }) {
			return LineError("UNSUPPORTED_DNS_LINE")
		}
		if !target.Capabilities.Weights && m.Weight != 1 {
			return LineError("UNSUPPORTED_WEIGHT")
		}
	}
	return nil
}

// LineDNSDesired keeps each new native object independent, even on recordset providers.
// It never adopts, splits or merges an existing provider object. / R-LINE-05, U-054。
func LineDNSDesired(groupID uint64, label string, members []LineMember, targets []LineTarget) ([]DNSDesired, error) {
	if !ValidNodeID(groupID) || !dnsLabelPattern.MatchString(label) {
		return nil, LineError("INVALID_REQUEST")
	}
	selected, err := SelectedLineIPs(members)
	if err != nil {
		return nil, err
	}
	result := []DNSDesired{}
	for _, target := range targets {
		if err = ValidateLineTarget(members, target); err != nil {
			return nil, err
		}
		for line, rows := range selected {
			for _, m := range rows {
				r := dnsprovider.Record{ZoneID: target.Zone.ID, Name: label + "." + target.Zone.Name, Type: "A", Values: []string{m.IP}, TTL: target.TTL, Line: line, Enabled: true}
				// 阿里云只有同一线路有多条记录时才能开权重（U-110）；单条记录不带权重，它本来就拿全部流量。
				// Aliyun refuses a weight switch for a lone record, which then never publishes.
				lone := target.Capabilities.WeightRequiresGroupEnabled && len(rows) == 1
				if target.Capabilities.Weights && !lone {
					weight := int64(m.Weight)
					r.Weight = &weight
				}
				d := DNSDesired{Key: fmt.Sprintf("line:%d:%d:%s:%s", groupID, target.RootDomainID, line, m.IPIdentity()), Kind: "LINE_A", Operation: "UPSERT", RootDomainID: target.RootDomainID, Record: r, NodeIDs: []uint64{m.NodeID}}
				if m.NodeIPID != 0 {
					d.NodeIPIDs = []uint64{m.NodeIPID}
				}
				if err = ValidateDNSDesired(&d); err != nil {
					return nil, err
				}
				result = append(result, d)
			}
		}
	}
	slices.SortFunc(result, func(a, b DNSDesired) int { return strings.Compare(a.Key, b.Key) })
	return result, nil
}
