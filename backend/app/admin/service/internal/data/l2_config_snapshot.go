package data

import (
	"context"
	"slices"
	"strconv"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2config"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"
)

// L2SnapshotSource reads only actual inventory. Sites and certificates remain
// real empty collections until their M5/M6 producers join the same fence. / U-037。
type L2SnapshotSource struct{}

func (L2SnapshotSource) Snapshot(ctx context.Context, c *ent.Client, b *configbundle.Bundle) ([]string, error) {
	configs, e := c.L2Config.Query().Order(l2config.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	if len(configs) == 0 {
		return []string{}, nil
	}
	if e = ensureL2NodePolicy(ctx, c, b); e != nil {
		return nil, e
	}
	if b.Node.Type == "L2" {
		b.L2 = nil
		return configbundle.RequiredCapabilities(*b), nil
	}
	if b.Node.Type != "L1" {
		return nil, biz.L2Error("INVALID_NODE")
	}
	snapshot := &configbundle.L2Snapshot{Configs: []configbundle.L2Config{}, Nodes: []configbundle.L2Node{}}
	seenNodes := map[uint64]bool{}
	for _, config := range configs {
		d := configbundle.L2Config{ID: strconv.FormatUint(config.ID, 10), Mode: string(config.Mode), LoadMethod: string(config.LoadMethod), Members: []l2policy.Member{}}
		members, e := c.L2Member.Query().Where(l2member.L2ConfigIDEQ(config.ID)).Order(l2member.ByNodeID(), l2member.ByConditionID()).All(ctx)
		if e != nil {
			return nil, e
		}
		for _, m := range members {
			member := l2policy.Member{NodeID: strconv.FormatUint(m.NodeID, 10), Weight: int(m.Weight)}
			if m.ConditionID != 0 {
				condition, e := l2ConditionRow(ctx, c, m.ConditionID)
				if e != nil {
					return nil, e
				}
				expr, e := l2policy.ParseExpression([]byte(condition.ExpressionJSON))
				if e != nil {
					return nil, biz.L2Error("INVALID_EXPRESSION")
				}
				member.Condition = &expr
			}
			d.Members = append(d.Members, member)
			if !seenNodes[m.NodeID] {
				target, e := nodeRow(ctx, c, m.NodeID)
				if e != nil {
					return nil, e
				}
				if target.Type == nil || *target.Type != node.TypeL2 {
					return nil, biz.L2Error("INVALID_MEMBER")
				}
				area, e := c.Area.Get(ctx, target.AreaID)
				if e != nil {
					return nil, e
				}
				available, e := lineNodeAvailable(ctx, c, target, 0)
				if e != nil {
					return nil, e
				}
				snapshot.Nodes = append(snapshot.Nodes, configbundle.L2Node{ID: member.NodeID, MainIP: target.MainIP, ProbePort: int(area.L2ProbePort), Available: available})
				seenNodes[m.NodeID] = true
			}
		}
		snapshot.Configs = append(snapshot.Configs, d)
	}
	slices.SortFunc(snapshot.Nodes, func(a, b configbundle.L2Node) int {
		ai, _ := strconv.ParseUint(a.ID, 10, 64)
		bi, _ := strconv.ParseUint(b.ID, 10, 64)
		if ai < bi {
			return -1
		}
		if ai > bi {
			return 1
		}
		return 0
	})
	b.L2 = snapshot
	return configbundle.RequiredCapabilities(*b), nil
}

// ensureL2NodePolicy upgrades the bundle to schema 2 with the node's
// authoritative L2 context. Schema 2 carries sites too, so both the L2 and the
// site sources call it; the second call is a no-op. / U-065, M6-slice S3.
func ensureL2NodePolicy(ctx context.Context, c *ent.Client, b *configbundle.Bundle) error {
	if b.Node.L2Policy != nil {
		return nil
	}
	id, e := strconv.ParseUint(b.Node.ID, 10, 64)
	if e != nil {
		return e
	}
	n, e := nodeRow(ctx, c, id)
	if e != nil {
		return e
	}
	a, e := c.Area.Get(ctx, n.AreaID)
	if e != nil {
		return e
	}
	labels, e := l2policy.NormalizeLabels(n.Labels)
	if e != nil {
		return biz.L2Error("INVALID_LABELS")
	}
	b.SchemaVersion = configbundle.L2SchemaVersion
	b.Node.L2Policy = &configbundle.L2NodePolicy{Context: l2policy.Context{AreaID: b.Node.AreaID, IsOverseas: a.IsOverseas, Labels: labels}, TrustedL1: []configbundle.L1Peer{}}
	if b.Node.Type == "L2" {
		peers, e := c.Node.Query().Where(node.TypeEQ(node.TypeL1), node.DeletedAtIsNil(), node.StatusEQ(node.StatusENABLED)).Order(node.ByID()).All(ctx)
		if e != nil {
			return e
		}
		for _, peer := range peers {
			available, e := lineNodeAvailable(ctx, c, peer, 0)
			if e != nil {
				return e
			}
			if !available {
				continue
			}
			ips, e := c.NodeIP.Query().Where(nodeip.NodeIDEQ(peer.ID), nodeip.EnabledEQ(true)).Order(nodeip.ByIP()).All(ctx)
			if e != nil {
				return e
			}
			addresses := []string{peer.MainIP}
			for _, ip := range ips {
				if !slices.Contains(addresses, ip.IP) {
					addresses = append(addresses, ip.IP)
				}
			}
			b.Node.L2Policy.TrustedL1 = append(b.Node.L2Policy.TrustedL1, configbundle.L1Peer{ID: strconv.FormatUint(peer.ID, 10), IPs: addresses})
		}
	}
	return nil
}

var _ ConfigSnapshotSource = L2SnapshotSource{}
