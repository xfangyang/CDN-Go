package data

import (
	"context"
	"slices"
	"strings"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
)

// DNSNodeReferences understands the four real DNS tables. Membership and monitor
// integration is added by M4-03/05; unknown populated tables still fail closed.
type DNSNodeReferences struct {
	DNS      *DNSRepo
	Lines    *LineGroupRepo
	Monitors *MonitorRepo
}

// dnsKnownTables are the cdn_dns_ tables whose rows never reference a node, so they
// never block node or line operations. cdn_dns_reconcile_action is an immutable
// approval of one DNS record repair (no node or line id); before M7 it was missing
// here, so the first "确认覆盖" on the reconcile page made every line-group list and
// package save fail with NODE_LIFECYCLE_ADAPTER_UNAVAILABLE. / R-DNS-03
var dnsKnownTables = []string{"cdn_dns_account", "cdn_dns_record_state", "cdn_dns_record_task", "cdn_dns_reconcile_action"}

func (r *DNSNodeReferences) unknown(ctx context.Context, c *ent.Client) error {
	query := "SELECT name FROM sqlite_master WHERE type='table'"
	if r.DNS.Nodes.driver == "postgres" {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema()"
	}
	rows, e := c.QueryContext(ctx, query)
	if e != nil {
		return e
	}
	var tables []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			_ = rows.Close()
			return e
		}
		if r.Lines != nil && slices.Contains([]string{"cdn_line_group", "cdn_line_member"}, name) {
			continue
		}
		if r.Monitors != nil && slices.Contains(monitorKnownTables, name) {
			continue
		}
		if strings.HasPrefix(name, "cdn_line_") || strings.HasPrefix(name, "cdn_monitor_") || strings.HasPrefix(name, "cdn_dns_") && !slices.Contains(dnsKnownTables, name) {
			tables = append(tables, name)
		}
	}
	e = rows.Err()
	_ = rows.Close()
	if e != nil {
		return e
	}
	for _, name := range tables {
		q, e := c.QueryContext(ctx, "SELECT COUNT(*) FROM \""+strings.ReplaceAll(name, "\"", "\"\"")+"\"")
		if e != nil {
			return e
		}
		var count int64
		if q.Next() {
			e = q.Scan(&count)
		}
		if e == nil {
			e = q.Err()
		}
		_ = q.Close()
		if e != nil {
			return e
		}
		if count > 0 {
			return biz.LifecycleError("ADAPTER_UNAVAILABLE")
		}
	}
	return nil
}
func (r *DNSNodeReferences) nodeUsed(ctx context.Context, c *ent.Client, nodeID, ipID uint64) (bool, error) {
	states, e := c.DNSRecordState.Query().All(ctx)
	if e != nil {
		return false, e
	}
	for _, s := range states {
		if _, own := managedLineGroup(s.RecordKey); r.Lines != nil && own {
			continue
		}
		active := s.ProviderRecordID != "" || s.IntentGeneration != 0 || s.ReadbackGeneration != s.DesiredGeneration
		if active && (nodeID != 0 && slices.Contains(s.NodeIds, nodeID) || ipID != 0 && slices.Contains(s.NodeIPIds, ipID)) {
			return true, nil
		}
	}
	tasks, e := c.DNSRecordTask.Query().Where(dnsUnfinishedTask()).All(ctx)
	if e != nil {
		return false, e
	}
	for _, t := range tasks {
		if r.Lines != nil {
			state, e := c.DNSRecordState.Get(ctx, t.StateID)
			if e != nil {
				return false, e
			}
			if _, own := managedLineGroup(state.RecordKey); own {
				continue
			}
		}
		if nodeID != 0 && slices.Contains(t.NodeIds, nodeID) || ipID != 0 && slices.Contains(t.NodeIPIds, ipID) {
			return true, nil
		}
	}
	return false, r.unknown(ctx, c)
}
func (r *DNSNodeReferences) Capture(ctx context.Context, c *ent.Client, n *ent.Node, ips []*ent.NodeIP) ([]biz.NodeLifecycleMember, error) {
	if r.Lines != nil {
		return r.captureLineMembers(ctx, c, n, ips)
	}
	used, e := r.nodeUsed(ctx, c, n.ID, 0)
	if e != nil {
		return nil, e
	}
	if used {
		return nil, biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	for _, ip := range ips {
		used, e = r.nodeUsed(ctx, c, 0, ip.ID)
		if e != nil {
			return nil, e
		}
		if used {
			return nil, biz.LifecycleError("ADAPTER_UNAVAILABLE")
		}
	}
	return []biz.NodeLifecycleMember{}, nil
}
func (r *DNSNodeReferences) ValidateReplacement(ctx context.Context, c *ent.Client, old, next *ent.Node, m []biz.NodeLifecycleMember, mapping map[uint64]uint64) error {
	if r.Lines != nil {
		return r.validateLineReplacement(ctx, c, old, next, m, mapping)
	}
	if len(m) > 0 {
		return biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	for _, id := range []uint64{old.ID, next.ID} {
		used, e := r.nodeUsed(ctx, c, id, 0)
		if e != nil {
			return e
		}
		if used {
			return biz.LifecycleError("ADAPTER_UNAVAILABLE")
		}
	}
	return nil
}
func (r *DNSNodeReferences) RestoreMembers(ctx context.Context, c *ent.Client, id uint64, m []biz.NodeLifecycleMember) error {
	if r.Lines != nil {
		if e := r.restoreLineMembers(ctx, c, id, m); e != nil {
			return e
		}
		groups, e := snapshotGroups(m)
		if e != nil {
			return e
		}
		return r.Lines.rememberPackageSwitchMembers(ctx, c, groups, []uint64{id}, r.DNS.Nodes.Now())
	}
	if len(m) > 0 {
		return biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	used, e := r.nodeUsed(ctx, c, id, 0)
	if e != nil {
		return e
	}
	if used {
		return biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	return nil
}
func (r *DNSNodeReferences) TransferMembers(ctx context.Context, c *ent.Client, old, next uint64, m []biz.NodeLifecycleMember, mapping map[uint64]uint64) error {
	if r.Lines != nil {
		if e := r.transferLineMembers(ctx, c, old, next, m, mapping); e != nil {
			return e
		}
		groups, e := snapshotGroups(m)
		if e != nil {
			return e
		}
		return r.Lines.rememberPackageSwitchMembers(ctx, c, groups, []uint64{old, next}, r.DNS.Nodes.Now())
	}
	if e := r.RestoreMembers(ctx, c, old, m); e != nil {
		return e
	}
	return r.RestoreMembers(ctx, c, next, m)
}
func (r *DNSNodeReferences) Withdraw(ctx context.Context, _ uint64, n *ent.Node, ips []*ent.NodeIP, m []biz.NodeLifecycleMember) error {
	if len(m) > 0 {
		return biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	_, e := r.Capture(ctx, r.DNS.Nodes.client, n, ips)
	return e
}
func (r *DNSNodeReferences) RestoreDNS(ctx context.Context, id uint64, n *ent.Node, ips []*ent.NodeIP, m []biz.NodeLifecycleMember) error {
	return r.Withdraw(ctx, id, n, ips, m)
}
func (r *DNSNodeReferences) DeleteMonitorTargets(ctx context.Context, c *ent.Client, id uint64) error {
	if r.Monitors != nil {
		if e := r.Monitors.deleteNodeTargets(ctx, c, id); e != nil {
			return e
		}
	}
	if r.Lines != nil {
		return r.deleteLineMembers(ctx, c, id)
	}
	return r.unknown(ctx, c)
}
func (r *DNSNodeReferences) CheckAreaDeletion(ctx context.Context, c *ent.Client, id uint64) error {
	if r.Monitors != nil {
		if e := r.Monitors.checkAreaDeletion(ctx, c, id); e != nil {
			return e
		}
	}
	if r.Lines != nil {
		return r.checkLineAreaDeletion(ctx, c, id)
	}
	return r.unknown(ctx, c)
}
func (r *DNSNodeReferences) CheckIPDeletion(ctx context.Context, c *ent.Client, ip *ent.NodeIP) error {
	if r.Lines != nil {
		return r.checkLineIPDeletion(ctx, c, ip)
	}
	used, e := r.nodeUsed(ctx, c, 0, ip.ID)
	if e != nil {
		return e
	}
	if used {
		return biz.NodeError("IP_IN_USE")
	}
	return nil
}
func (r *DNSNodeReferences) DeleteIPMonitorTargets(ctx context.Context, c *ent.Client, ip *ent.NodeIP) error {
	if r.Monitors != nil {
		return r.Monitors.deleteIPTargets(ctx, c, ip)
	}
	return r.unknown(ctx, c)
}

var _ NodeLifecycleReferences = (*DNSNodeReferences)(nil)
var _ NodeReferenceChecks = (*DNSNodeReferences)(nil)
