package data

import (
	"context"
	"math"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
)

// ProjectPackageHTTPSite runs within the configuration snapshot fence. It uses
// existing package placement and reasons, and the sold snapshot's R-PKG-11 limit.
// U-081：只为真实启用或替换的预同步目标暂纳入已恢复成员。
func (r *UserPackageRepo) ProjectPackageHTTPSite(ctx context.Context, c *ent.Client, nodeID uint64, site *configbundle.HTTPSitePolicy, now time.Time) (bool, error) {
	if site == nil {
		return false, configbundle.ErrInvalid
	}
	owner, err := agentproto.ParseID(site.UserID)
	if err != nil || owner > math.MaxUint32 {
		return false, biz.UserPackageError("NOT_FOUND")
	}
	packageID, err := agentproto.ParseID(site.UserPackageID)
	if err != nil {
		return false, biz.UserPackageError("NOT_FOUND")
	}
	placed, reasons, err := UserPackageConfig(ctx, c, nodeID, packageID, uint32(owner), site.DisableReasons, now)
	if err != nil || !placed {
		return false, err
	}
	pkg, err := readUserPackage(ctx, c, packageID, uint32(owner))
	if err != nil {
		return false, err
	}
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return false, err
	}
	limit := snapshot.GetConnectionLimit()
	if limit > 0 {
		members, err := r.lines.packageConnectionMembers(ctx, c, pkg.LineGroupID, nodeID)
		if err != nil {
			return false, err
		}
		share, available, err := biz.PackageNodeConnectionShare(limit, members)
		if err != nil || !available {
			return false, err
		}
		limit = share
	}
	site.PackageConnectionLimit = limit
	site.DisableReasons = reasons
	return true, nil
}

// Only the restoring node's configuration may use its staged members. The
// regular membership read and DNS-stage exception keep their normal semantics.
func (r *LineGroupRepo) packageConnectionMembers(ctx context.Context, c *ent.Client, groupID, targetID uint64) ([]biz.LineMember, error) {
	members, err := r.Members(ctx, c, groupID, 0)
	if err != nil {
		return nil, err
	}
	target, err := nodeRow(ctx, c, targetID)
	if err != nil {
		return nil, err
	}
	if target.Status != node.StatusENABLED || target.LifecycleOperationID == 0 {
		return members, nil
	}
	op, err := c.NodeLifecycleOperation.Get(ctx, target.LifecycleOperationID)
	if err != nil {
		return nil, err
	}
	if op.NodeID != targetID || op.Status == nodelifecycleoperation.StatusDONE || op.ConfigGeneration == 0 ||
		(op.Action != nodelifecycleoperation.ActionENABLE && op.Action != nodelifecycleoperation.ActionREPLACE) {
		return members, nil
	}
	switch op.Stage {
	case "SYNC_CONFIG", "ENSURE_KEY", "RESTORE_DNS", "REVOKE_KEYS", "DELETE_FINALIZE", "COMPLETE":
	default:
		return members, nil
	}
	restored := make(map[uint64]biz.NodeLifecycleMember)
	for _, member := range op.MemberSnapshot {
		if member.Source == "line" && member.LineID == groupID {
			restored[member.ID] = member
		}
	}
	for i := range members {
		member := &members[i]
		snapshot, exists := restored[member.ID]
		if !exists || member.NodeID != targetID || !member.Enabled {
			continue
		}
		if !sameLineConfiguration(snapshotLineMember(snapshot, targetID), *member) {
			return nil, biz.LineError("MEMBER_CONFLICT")
		}
		if member.NodeIPID != 0 {
			ip, err := c.NodeIP.Get(ctx, member.NodeIPID)
			if err != nil {
				return nil, err
			}
			if !ip.Enabled {
				continue
			}
		}
		member.Available = true
		if r.MonitorAvailability != nil {
			member.Available, err = r.MonitorAvailability(ctx, c, member.NodeID, member.NodeIPID)
			if err != nil {
				return nil, err
			}
		}
	}
	return members, nil
}

type packageConnectionLine struct {
	id      uint64
	before  []biz.LineMember
	byLimit map[uint32][]uint64
}

func (r *LineGroupRepo) packageConnectionsConfigured() bool {
	return r != nil && r.DNS != nil && r.DNS.PackageDNS != nil
}

// Only live sold snapshots with a finite limit can change a serving node's share.
// A stopped package still owns its placement and can resume before expiry.
func (r *LineGroupRepo) limitedPackagePlacements(ctx context.Context, c *ent.Client, groupID uint64, now time.Time) (map[uint32][]uint64, error) {
	if !r.packageConnectionsConfigured() {
		return nil, nil
	}
	packages, err := c.UserPackage.Query().Where(userpackage.LineGroupIDEQ(groupID),
		userpackage.StatusNEQ(userpackage.StatusDELETED), userpackage.StartedAtLTE(now), userpackage.ExpiresAtGT(now)).
		Select(userpackage.FieldID, userpackage.FieldLineGroupID, userpackage.FieldBackupLineGroupID, userpackage.FieldPlanSnapshotJSON).All(ctx)
	if err != nil {
		return nil, err
	}
	byLimit := make(map[uint32][]uint64)
	for _, pkg := range packages {
		snapshot, err := soldPackageBaseSnapshot(pkg)
		if err != nil {
			return nil, err
		}
		if limit := snapshot.GetConnectionLimit(); limit > 0 {
			byLimit[limit] = append(byLimit[limit], packageLineIDs(pkg)...)
		}
	}
	return byLimit, nil
}

func packageConnectionPeers(ctx context.Context, c *ent.Client, byLimit map[uint32][]uint64, before, after []biz.LineMember) ([]uint64, error) {
	var groups []uint64
	for limit, placements := range byLimit {
		oldShare, oldAvailable, err := biz.PackageNodeConnectionShare(limit, before)
		if err != nil {
			return nil, err
		}
		share, available, err := biz.PackageNodeConnectionShare(limit, after)
		if err != nil {
			return nil, err
		}
		if oldShare != share || oldAvailable != available {
			groups = append(groups, placements...)
		}
	}
	if len(groups) == 0 {
		return nil, nil
	}
	var ids []uint64
	if err := c.LineMember.Query().Where(linemember.LineGroupIDIn(unionDNSIDs(nil, groups)...)).Select(linemember.FieldNodeID).Scan(ctx, &ids); err != nil {
		return nil, err
	}
	return c.Node.Query().Where(node.IDIn(ids...), node.StatusEQ(node.StatusENABLED), node.DeletedAtIsNil(), node.TypeNotNil()).IDs(ctx)
}

func (r *LineGroupRepo) capturePackageConnectionLines(ctx context.Context, c *ent.Client, groupIDs []uint64, now time.Time) ([]packageConnectionLine, error) {
	var result []packageConnectionLine
	for _, id := range unionDNSIDs(nil, groupIDs) {
		byLimit, err := r.limitedPackagePlacements(ctx, c, id, now)
		if err != nil {
			return nil, err
		}
		if len(byLimit) == 0 {
			continue
		}
		before, err := r.Members(ctx, c, id, 0)
		if err != nil {
			return nil, err
		}
		result = append(result, packageConnectionLine{id: id, before: before, byLimit: byLimit})
	}
	return result, nil
}

// Record only applied availability changes. Callers hold the same inventory
// fence across the read, mutation and configuration outbox write.
func (r *LineGroupRepo) recordPackageConnectionChangesTx(ctx context.Context, tx *ent.Tx, previous []packageConnectionLine, now time.Time) error {
	for _, line := range previous {
		after, err := r.Members(ctx, tx.Client(), line.id, 0)
		if err != nil {
			return err
		}
		ids, err := packageConnectionPeers(ctx, tx.Client(), line.byLimit, line.before, after)
		if err != nil {
			return err
		}
		if err = RecordConfigChangeTx(ctx, tx, "line_group", line.id, "PACKAGE_CONNECTION_LIMIT_CHANGED", ids, now); err != nil {
			return err
		}
	}
	return nil
}
