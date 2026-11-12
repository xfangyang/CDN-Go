package data

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
)

func lineSnapshotUsed(ctx context.Context, c *ent.Client, groupID uint64) (bool, error) {
	nodes, e := c.Node.Query().Where(node.StatusEQ(node.StatusDISABLED), node.DeletedAtIsNil()).All(ctx)
	if e != nil {
		return false, e
	}
	for _, n := range nodes {
		if n.LifecycleOperationID == 0 {
			continue
		}
		op, e := c.NodeLifecycleOperation.Get(ctx, n.LifecycleOperationID)
		if e != nil {
			return false, e
		}
		for _, m := range op.MemberSnapshot {
			if m.Source == "line" && m.LineID == groupID {
				return true, nil
			}
		}
	}
	return false, nil
}

func (r *DNSNodeReferences) ValidateRestore(ctx context.Context, c *ent.Client, id uint64, m []biz.NodeLifecycleMember) error {
	if r.Lines != nil {
		return r.restoreLineMembers(ctx, c, id, m)
	}
	if len(m) > 0 {
		return biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	return r.unknown(ctx, c)
}

func managedLineGroup(key string) (uint64, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 6 || parts[0] != "line" || !slices.Contains(biz.LineCodes(), parts[3]) {
		return 0, false
	}
	var group uint64
	for _, i := range []int{1, 2, 4, 5} {
		id, e := strconv.ParseUint(parts[i], 10, 64)
		if e != nil || strconv.FormatUint(id, 10) != parts[i] || i != 5 && !biz.ValidNodeID(id) || i == 5 && id != 0 && !biz.ValidNodeID(id) {
			return 0, false
		}
		if i == 1 {
			group = id
		}
	}
	return group, true
}

func (r *DNSNodeReferences) captureLineMembers(ctx context.Context, c *ent.Client, n *ent.Node, ips []*ent.NodeIP) ([]biz.NodeLifecycleMember, error) {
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
	rows, e := c.LineMember.Query().Where(linemember.NodeIDEQ(n.ID)).Order(linemember.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	result := make([]biz.NodeLifecycleMember, 0, len(rows))
	for _, m := range rows {
		result = append(result, biz.NodeLifecycleMember{Source: "line", ID: m.ID, NodeIPID: m.NodeIPID, Address: m.IPSnapshot, LineID: m.LineGroupID, DNSLine: m.DNSLine, Role: string(m.Role), BackupDefault: m.BackupDefault, Weight: m.Weight, Enabled: m.Enabled, Revision: m.Revision})
	}
	return result, nil
}

func snapshotLineMember(m biz.NodeLifecycleMember, nodeID uint64) biz.LineMember {
	return biz.LineMember{ID: m.ID, NodeID: nodeID, NodeIPID: m.NodeIPID, IP: m.Address, DNSLine: m.DNSLine, Role: m.Role, Weight: m.Weight, BackupDefault: m.BackupDefault, Enabled: m.Enabled, Revision: m.Revision}
}
func snapshotGroups(members []biz.NodeLifecycleMember) ([]uint64, error) {
	ids := []uint64{}
	for _, m := range members {
		if m.Source != "line" || !biz.ValidNodeID(m.ID) || !biz.ValidNodeID(m.LineID) {
			return nil, biz.LifecycleError("ADAPTER_UNAVAILABLE")
		}
		ids = append(ids, m.LineID)
	}
	return unionDNSIDs(nil, ids), nil
}

func (r *NodeLifecycleRepo) captureLifecyclePackageConnections(ctx context.Context, c *ent.Client, members []biz.NodeLifecycleMember, now time.Time) (*LineGroupRepo, []packageConnectionLine, error) {
	refs, ok := r.References.(*DNSNodeReferences)
	if !ok || refs == nil || !refs.Lines.packageConnectionsConfigured() {
		return nil, nil, nil
	}
	groups, err := snapshotGroups(members)
	if err != nil {
		return nil, nil, err
	}
	previous, err := refs.Lines.capturePackageConnectionLines(ctx, c, groups, now)
	return refs.Lines, previous, err
}

func (r *DNSNodeReferences) restoreLineMembers(ctx context.Context, c *ent.Client, id uint64, m []biz.NodeLifecycleMember) error {
	groups, e := snapshotGroups(m)
	if e != nil {
		return e
	}
	for _, snap := range m {
		row, e := c.LineMember.Get(ctx, snap.ID)
		if e != nil {
			return e
		}
		if row.NodeID != id || row.LineGroupID != snap.LineID || !sameLineConfiguration(snapshotLineMember(snap, id), biz.LineMember{NodeID: row.NodeID, NodeIPID: row.NodeIPID, IP: row.IPSnapshot, DNSLine: row.DNSLine, Role: string(row.Role), Weight: row.Weight, BackupDefault: row.BackupDefault, Enabled: row.Enabled}) {
			return biz.LineError("MEMBER_CONFLICT")
		}
	}
	for _, g := range groups {
		members, e := r.Lines.Members(ctx, c, g, 0)
		if e != nil {
			return e
		}
		targets, e := r.Lines.groupTargets(ctx, c, g)
		if e != nil {
			return e
		}
		for _, t := range targets {
			if e = biz.ValidateLineTarget(members, t); e != nil {
				return e
			}
		}
	}
	return r.unknown(ctx, c)
}

func (r *DNSNodeReferences) validateLineReplacement(ctx context.Context, c *ent.Client, old, next *ent.Node, m []biz.NodeLifecycleMember, mapping map[uint64]uint64) error {
	if e := r.restoreLineMembers(ctx, c, old.ID, m); e != nil {
		return e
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
	ips, e := c.NodeIP.Query().All(ctx)
	if e != nil {
		return e
	}
	newIPs := []biz.NodeLifecycleIP{}
	for _, ip := range ips {
		if ip.NodeID == next.ID {
			newIPs = append(newIPs, biz.NodeLifecycleIP{ID: ip.ID, Address: ip.IP})
		}
	}
	mapped, e := biz.ReplacedMembers(m, next.MainIP, newIPs, mapping)
	if e != nil {
		return e
	}
	groups, e := snapshotGroups(m)
	if e != nil {
		return e
	}
	for _, g := range groups {
		before, e := r.Lines.Members(ctx, c, g, 0)
		if e != nil {
			return e
		}
		after := []biz.LineMember{}
		for _, member := range before {
			if member.NodeID != old.ID {
				after = append(after, member)
			}
		}
		for _, member := range mapped {
			if member.LineID == g {
				after = append(after, snapshotLineMember(member, next.ID))
			}
		}
		if e = biz.ValidateLineMembers(after); e != nil {
			return e
		}
		targets, e := r.Lines.groupTargets(ctx, c, g)
		if e != nil {
			return e
		}
		for _, t := range targets {
			if e = biz.ValidateLineTarget(after, t); e != nil {
				return e
			}
		}
	}
	return nil
}

func (r *DNSNodeReferences) transferLineMembers(ctx context.Context, c *ent.Client, oldID, nextID uint64, m []biz.NodeLifecycleMember, mapping map[uint64]uint64) error {
	old, e := nodeRow(ctx, c, oldID)
	if e != nil {
		return e
	}
	next, e := nodeRow(ctx, c, nextID)
	if e != nil {
		return e
	}
	if e = r.validateLineReplacement(ctx, c, old, next, m, mapping); e != nil {
		return e
	}
	ips, e := c.NodeIP.Query().All(ctx)
	if e != nil {
		return e
	}
	newIPs := []biz.NodeLifecycleIP{}
	for _, ip := range ips {
		if ip.NodeID == nextID {
			newIPs = append(newIPs, biz.NodeLifecycleIP{ID: ip.ID, Address: ip.IP})
		}
	}
	mapped, e := biz.ReplacedMembers(m, next.MainIP, newIPs, mapping)
	if e != nil {
		return e
	}
	for _, member := range mapped {
		if e = c.LineMember.UpdateOneID(member.ID).SetNodeID(nextID).SetNodeIPID(member.NodeIPID).SetIPSnapshot(member.Address).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
	}
	groups, e := snapshotGroups(m)
	if e != nil {
		return e
	}
	if len(groups) > 0 {
		_, e = c.LineGroup.Update().Where(linegroup.IDIn(groups...)).AddRevision(1).Save(ctx)
	}
	return e
}

// PrepareDNSTx is called with the lifecycle's fenced transaction, never with a nested lock.
func (r *DNSNodeReferences) PrepareDNSTx(ctx context.Context, tx *ent.Tx, op *ent.NodeLifecycleOperation, restore bool) (bool, error) {
	subject := op.NodeID
	if !restore && op.Action == nodelifecycleoperation.ActionREPLACE {
		subject = op.SourceNodeID
	}
	n, e := nodeRow(ctx, tx.Client(), subject)
	if e != nil {
		return false, e
	}
	ips, e := tx.NodeIP.Query().All(ctx)
	if e != nil {
		return false, e
	}
	nodeIPs := []*ent.NodeIP{}
	for _, ip := range ips {
		if ip.NodeID == subject {
			nodeIPs = append(nodeIPs, ip)
		}
	}
	if r.Lines == nil {
		_, e := r.Capture(ctx, tx.Client(), n, nodeIPs)
		if len(op.MemberSnapshot) > 0 && e == nil {
			e = biz.LifecycleError("ADAPTER_UNAVAILABLE")
		}
		return e == nil, e
	}
	if _, e = r.captureLineMembers(ctx, tx.Client(), n, nodeIPs); e != nil {
		return false, e
	}
	if e = r.restoreLineMembers(ctx, tx.Client(), subject, op.MemberSnapshot); e != nil {
		return false, e
	}
	groups, e := snapshotGroups(op.MemberSnapshot)
	if e != nil {
		return false, e
	}
	states, e := tx.DNSRecordState.Query().All(ctx)
	if e != nil {
		return false, e
	}
	for _, s := range states {
		if slices.Contains(s.NodeIds, subject) {
			if g, own := managedLineGroup(s.RecordKey); own {
				groups = append(groups, g)
			}
		}
	}
	groups = unionDNSIDs(nil, groups)
	ready := true
	for _, gID := range groups {
		g, e := tx.LineGroup.Get(ctx, gID)
		if ent.IsNotFound(e) {
			for _, s := range states {
				if id, own := managedLineGroup(s.RecordKey); own && id == gID {
					if string(s.Operation) != "DELETE" {
						return false, biz.LineError("MEMBER_CONFLICT")
					}
					ready = ready && s.ReadbackGeneration == s.DesiredGeneration && s.IntentGeneration == 0 && s.ProviderRecordID == ""
				}
			}
			continue
		}
		if e != nil {
			return false, e
		}
		allowOperation := uint64(0)
		if restore {
			allowOperation = op.ID
		}
		members, e := r.Lines.Members(ctx, tx.Client(), g.ID, allowOperation)
		if e != nil {
			return false, e
		}
		targets, e := r.Lines.groupTargets(ctx, tx.Client(), g.ID)
		if e != nil {
			return false, e
		}
		current, _, e := r.Lines.ReconcileTx(ctx, tx, g, members, targets)
		if e != nil {
			return false, e
		}
		for _, s := range current {
			ready = ready && s.ReadbackGeneration == s.DesiredGeneration && s.IntentGeneration == 0
		}
	}
	return ready, nil
}

// GuardTask also fences an older queued UPSERT between node disable and its withdrawal generation.
func (r *LineGroupRepo) GuardTask(ctx context.Context, c *ent.Client, t *ent.DNSRecordTask) error {
	s, e := c.DNSRecordState.Get(ctx, t.StateID)
	if e != nil {
		return e
	}
	if _, own := managedLineGroup(s.RecordKey); !own || string(t.Operation) != "UPSERT" {
		return nil
	}
	if e = (&DNSNodeReferences{DNS: r.DNS, Lines: r, Monitors: r.Monitors}).unknown(ctx, c); e != nil {
		return e
	}
	for _, id := range t.NodeIds {
		n, e := nodeRow(ctx, c, id)
		if e != nil {
			return e
		}
		available, e := lineNodeAvailable(ctx, c, n, n.LifecycleOperationID)
		if e != nil {
			return e
		}
		if !available {
			return &biz.TaskDeferred{Reason: "DNS_NODE_NOT_READY", Delay: 5 * time.Second}
		}
	}
	for _, id := range t.NodeIPIds {
		ip, e := c.NodeIP.Get(ctx, id)
		if e != nil {
			return e
		}
		if !ip.Enabled {
			return &biz.TaskDeferred{Reason: "DNS_IP_NOT_READY", Delay: 5 * time.Second}
		}
	}
	return nil
}

func (r *DNSNodeReferences) deleteLineMembers(ctx context.Context, c *ent.Client, id uint64) error {
	if e := r.unknown(ctx, c); e != nil {
		return e
	}
	rows, e := c.LineMember.Query().Where(linemember.NodeIDEQ(id)).All(ctx)
	if e != nil {
		return e
	}
	groups := []uint64{}
	for _, m := range rows {
		groups = append(groups, m.LineGroupID)
	}
	groups = unionDNSIDs(nil, groups)
	if _, e = c.LineMember.Delete().Where(linemember.NodeIDEQ(id)).Exec(ctx); e != nil {
		return e
	}
	if len(groups) > 0 {
		_, e = c.LineGroup.Update().Where(linegroup.IDIn(groups...)).AddRevision(1).Save(ctx)
	}
	return e
}
func (r *DNSNodeReferences) checkLineAreaDeletion(ctx context.Context, c *ent.Client, id uint64) error {
	used, e := c.LineGroup.Query().Where(linegroup.AreaIDEQ(id)).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.NodeError("AREA_IN_USE")
	}
	return r.unknown(ctx, c)
}
func (r *DNSNodeReferences) checkLineIPDeletion(ctx context.Context, c *ent.Client, ip *ent.NodeIP) error {
	used, e := c.LineMember.Query().Where(linemember.NodeIPIDEQ(ip.ID)).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.NodeError("IP_IN_USE")
	}
	states, e := c.DNSRecordState.Query().Where(dnsrecordstate.Or(dnsrecordstate.ProviderRecordIDNEQ(""), dnsrecordstate.IntentGenerationNEQ(0))).All(ctx)
	if e != nil {
		return e
	}
	for _, s := range states {
		if slices.Contains(s.NodeIPIds, ip.ID) {
			return biz.NodeError("IP_IN_USE")
		}
	}
	tasks, e := c.DNSRecordTask.Query().Where(dnsUnfinishedTask()).All(ctx)
	if e != nil {
		return e
	}
	for _, t := range tasks {
		if slices.Contains(t.NodeIPIds, ip.ID) {
			return biz.NodeError("IP_IN_USE")
		}
	}
	// A disabled node's unconsumed snapshot remains a reference even if inventory was corrupted.
	n, e := nodeRow(ctx, c, ip.NodeID)
	if e != nil {
		return e
	}
	if string(n.Status) == "DISABLED" && n.LifecycleOperationID != 0 {
		op, e := c.NodeLifecycleOperation.Get(ctx, n.LifecycleOperationID)
		if e != nil {
			return e
		}
		for _, m := range op.MemberSnapshot {
			if m.NodeIPID == ip.ID {
				return biz.NodeError("IP_IN_USE")
			}
		}
	}
	return r.unknown(ctx, c)
}

var _ NodeLifecycleDNSTransactions = (*DNSNodeReferences)(nil)

func (r *DNSNodeReferences) NodeIPChangedTx(ctx context.Context, tx *ent.Tx, ip *ent.NodeIP) error {
	if r.Monitors != nil {
		if e := r.Monitors.syncTargetsTx(ctx, tx); e != nil {
			return e
		}
	}
	if r.Lines == nil {
		return r.unknown(ctx, tx.Client())
	}
	rows, e := tx.LineMember.Query().Where(linemember.NodeIPIDEQ(ip.ID)).All(ctx)
	if e != nil {
		return e
	}
	groups := []uint64{}
	for _, m := range rows {
		groups = append(groups, m.LineGroupID)
	}
	groups = unionDNSIDs(nil, groups)
	now := r.DNS.Nodes.Now()
	for _, id := range groups {
		g, e := lineGroupRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		members, e := r.Lines.Members(ctx, tx.Client(), id, 0)
		if e != nil {
			return e
		}
		targets, e := r.Lines.groupTargets(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if _, _, e = r.Lines.ReconcileTx(ctx, tx, g, members, targets); e != nil {
			return e
		}
		peers, e := r.Lines.packageIPConnectionPeers(ctx, tx.Client(), id, ip, members, now)
		if e != nil {
			return e
		}
		if e = RecordConfigChangeTx(ctx, tx, "line_group", id, "PACKAGE_CONNECTION_LIMIT_CHANGED", peers, now); e != nil {
			return e
		}
	}
	return nil
}

// NodeIPChangedTx is called only when Enabled flips. Read the node's existing
// lifecycle and monitor availability to reconstruct the previous IP selection.
func (r *LineGroupRepo) packageIPConnectionPeers(ctx context.Context, c *ent.Client, groupID uint64, ip *ent.NodeIP, members []biz.LineMember, now time.Time) ([]uint64, error) {
	byLimit, err := r.limitedPackagePlacements(ctx, c, groupID, now)
	if err != nil || len(byLimit) == 0 {
		return nil, err
	}
	var available bool
	if !ip.Enabled {
		_, available, err = resolveLineIP(ctx, c, ip.NodeID, 0, 0)
		if err != nil {
			return nil, err
		}
		if available && r.MonitorAvailability != nil {
			available, err = r.MonitorAvailability(ctx, c, ip.NodeID, ip.ID)
			if err != nil {
				return nil, err
			}
		}
	}
	before := slices.Clone(members)
	for i := range before {
		if before[i].NodeIPID == ip.ID && before[i].NodeID == ip.NodeID {
			before[i].Available = available
		}
	}
	return packageConnectionPeers(ctx, c, byLimit, before, members)
}
