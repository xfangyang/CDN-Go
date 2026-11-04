package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/l2policy"
	"math"
	"net/netip"
	"strings"
)

// R-NODE-01/04: additional addresses share their node and cannot alias its primary address.
func AdditionalIPv4(main string, values []string) ([]string, error) {
	if len(values) == 0 || len(values) > 4096 {
		return nil, NodeError("INVALID_IP")
	}
	result := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		ip, err := netip.ParseAddr(strings.TrimSpace(value))
		if err != nil || !ip.Is4() || ip.String() == main {
			return nil, NodeError("INVALID_IP")
		}
		if !seen[ip.String()] {
			seen[ip.String()] = true
			result = append(result, ip.String())
		}
	}
	return result, nil
}
func ValidateNode(d *pb.Node) error {
	if d == nil || !ValidNodeID(d.GetAreaId()) || strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 100 || len(d.GetRemark()) > 2000 {
		return NodeError("INVALID_NODE")
	}
	if d.Type != nil && d.GetType() != pb.NodeType_NODE_TYPE_L1 && d.GetType() != pb.NodeType_NODE_TYPE_L2 {
		return NodeError("INVALID_TYPE")
	}
	for _, v := range []uint64{d.GetBandwidthLimitBps(), d.GetMonthlyTrafficLimitBytes(), d.GetCacheMaxSize()} {
		if v > math.MaxInt64 {
			return NodeError("INVALID_LIMIT")
		}
	}
	if _, err := LegacyNodeOverrides(d.CacheDir, d.LogDir, d.CacheMaxSize); err != nil {
		return err
	}

	name := strings.TrimSpace(d.GetName())
	d.Name = &name
	labels, err := l2policy.NormalizeLabels(d.Labels)
	if err != nil {
		return NodeError("INVALID_LABELS")
	}
	d.Labels = labels
	return nil
}
func CheckNodeEditableInput(d *pb.Node) error {
	if d == nil || d.Id != 0 || d.MainIp != "" || d.Status != pb.NodeStatus_NODE_STATUS_UNSPECIFIED || d.Revision != 0 || len(d.AdditionalIps) > 0 || d.Online || d.LastHeartbeatAt != nil || d.AgentVersion != "" || d.OpenrestyVersion != "" || d.CreatedAt != nil || d.UpdatedAt != nil {
		return NodeError("READ_ONLY_FIELD")
	}
	return nil
}
