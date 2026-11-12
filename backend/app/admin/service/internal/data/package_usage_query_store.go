package data

import (
	"context"
	"maps"
	"slices"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
)

// StoreHeartbeatTx runs after the authenticated node heartbeat update, under
// the inventory and node locks. Ordinary heartbeats without evidence still work.
// U-082/U-083：在认证心跳事务中核验配置、投放和套餐归属。
func (r *PackageUsageQueryRepo) StoreHeartbeatTx(ctx context.Context, tx *ent.Tx, nodeID, appliedVersion uint64, received time.Time, sample *agentpb.PackageActivity) error {
	if sample == nil || sample.ConfigVersion != appliedVersion {
		return nil
	}
	fresh, err := packageActivityEvidence(nodeID, received, sample)
	if err != nil {
		return err
	}
	if len(fresh.Connections) == 0 && len(fresh.TrafficMinutes) == 0 {
		return nil
	}
	client := tx.Client()
	entry, err := visitorEntryNodes(client).Where(node.IDEQ(nodeID)).Exist(ctx)
	if err != nil || !entry {
		return err
	}
	applied, err := r.appliedConfig(ctx, client, nodeID, fresh)
	if err != nil || applied == nil {
		return err
	}
	if applied.nodeType != string(node.TypeL1) || len(applied.owners) == 0 {
		return nil
	}
	previous, err := readPackageActivity(ctx, client, nodeID)
	if err != nil {
		return err
	}
	ids := make(map[uint64]struct{})
	add := func(evidence *ent.NodePackageActivity) {
		for id := range evidence.Connections {
			if applied.owners[id] != 0 {
				ids[id] = struct{}{}
			}
		}
		for id := range evidence.TrafficMinutes {
			if applied.owners[id] != 0 {
				ids[id] = struct{}{}
			}
		}
	}
	add(fresh)
	if samePackageActivityConfig(fresh, previous) {
		add(previous)
	}
	if len(ids) == 0 {
		return nil
	}
	allowed, err := packageActivityPlacements(ctx, client, nodeID, slices.Sorted(maps.Keys(ids)), applied.owners, received)
	if err != nil {
		return err
	}
	return persistPackageActivityTx(ctx, tx, received, fresh, previous, allowed)
}

func packageActivityPlacements(ctx context.Context, client *ent.Client, nodeID uint64, ids []uint64, owners map[uint64]uint64, now time.Time) (map[uint64]bool, error) {
	var groups []uint64
	if err := client.LineMember.Query().Where(linemember.NodeIDEQ(nodeID)).
		Select(linemember.FieldLineGroupID).Scan(ctx, &groups); err != nil {
		return nil, err
	}
	packages, err := client.UserPackage.Query().Where(userpackage.IDIn(ids...), userpackage.StatusNEQ(userpackage.StatusDELETED)).
		Select(userpackage.FieldID, userpackage.FieldUserID, userpackage.FieldLineGroupID, userpackage.FieldBackupLineGroupID,
			userpackage.FieldExpiresAt).All(ctx)
	if err != nil {
		return nil, err
	}
	changes, err := packageConfigSwitches(client).Where(packagechange.UserPackageIDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byPackage := make(map[uint64]*ent.PackageChange, len(changes))
	for _, change := range changes {
		byPackage[change.UserPackageID] = change
	}
	allowed := make(map[uint64]bool, len(packages))
	for _, pkg := range packages {
		if owners[pkg.ID] == 0 || owners[pkg.ID] != pkg.UserID {
			continue
		}
		placement, err := packagePlacementForSwitch(pkg, byPackage[pkg.ID], now)
		if err != nil {
			return nil, err
		}
		if len(placement.primariesAtNode(nodeID, groups)) > 0 {
			allowed[pkg.ID] = true
		}
	}
	return allowed, nil
}

func readPackageActivity(ctx context.Context, client *ent.Client, nodeID uint64) (*ent.NodePackageActivity, error) {
	row, err := client.NodePackageActivity.Get(ctx, nodeID)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// Persist the accepted evidence under the heartbeat's existing node lock.
// U-082：只在同一配置身份内合并采样窗口，配置切换不沿用旧数据。
func persistPackageActivityTx(ctx context.Context, tx *ent.Tx, now time.Time, fresh, previous *ent.NodePackageActivity, allowed map[uint64]bool) error {
	filterPackageActivityEvidence(fresh, allowed)
	if len(fresh.Connections) == 0 && len(fresh.TrafficMinutes) == 0 {
		return nil
	}
	if previous == nil {
		return tx.NodePackageActivity.Create().SetID(fresh.ID).
			SetConfigVersion(fresh.ConfigVersion).SetConfigSha256(fresh.ConfigSha256).
			SetNillableSampledAt(fresh.SampledAt).SetConnections(fresh.Connections).
			SetTrafficMinutes(fresh.TrafficMinutes).Exec(ctx)
	}
	mergePackageActivityEvidence(now, fresh, previous)
	filterPackageActivityEvidence(fresh, allowed)
	update := tx.NodePackageActivity.UpdateOneID(fresh.ID).
		SetConfigVersion(fresh.ConfigVersion).SetConfigSha256(fresh.ConfigSha256).
		SetConnections(fresh.Connections).SetTrafficMinutes(fresh.TrafficMinutes)
	if fresh.SampledAt == nil {
		update.ClearSampledAt()
	} else {
		update.SetSampledAt(*fresh.SampledAt)
	}
	return update.Exec(ctx)
}
