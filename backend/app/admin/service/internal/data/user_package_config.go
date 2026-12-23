package data

import (
	"context"
	"slices"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
)

func packageLineIDs(p *ent.UserPackage) []uint64 {
	return packageConfigLineIDs(p.LineGroupID, p.BackupLineGroupID)
}

type packageConfigPlacement struct {
	currentPrimary uint64
	currentLines   []uint64
	oldPrimary     uint64
	oldLines       []uint64
	oldNodes       []uint64
}

// R-CFG-02/U-087/U-088: serving and observability use the same effective
// placement. An expired in-flight package is still projected as stopped.
func packagePlacementForSwitch(p *ent.UserPackage, change *ent.PackageChange, now time.Time) (packageConfigPlacement, error) {
	placement := packageConfigPlacement{currentPrimary: p.LineGroupID, currentLines: packageLineIDs(p)}
	if change == nil || change.Status == packagechange.StatusCANCELLED {
		return placement, nil
	}
	state, err := readPackageSwitchState(change)
	if err != nil {
		return placement, err
	}
	switch state.Phase {
	case packageSwitchPublishing, packageSwitchDNS, packageSwitchDraining:
	case packageSwitchWithdrawing:
		if now.Before(p.ExpiresAt) || change.Status == packagechange.StatusFAILED {
			return placement, nil
		}
	default:
		return placement, nil
	}
	placement.oldPrimary = change.OldLineGroupID
	placement.oldLines = packageConfigLineIDs(change.OldLineGroupID, change.OldBackupLineGroupID)
	placement.oldNodes = state.Config.OldNodes
	return placement, nil
}

func packageConfigSwitches(c *ent.Client) *ent.PackageChangeQuery {
	return c.PackageChange.Query().Where(packagechange.SwitchGenerationGT(0),
		packagechange.StatusIn(packagechange.StatusPUBLISHING, packagechange.StatusSWITCHING_DNS, packagechange.StatusDRAINING, packagechange.StatusFAILED))
}

func readPackageConfigPlacement(ctx context.Context, c *ent.Client, p *ent.UserPackage, now time.Time) (packageConfigPlacement, error) {
	change, err := packageConfigSwitches(c).Where(packagechange.UserPackageIDEQ(p.ID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return packageConfigPlacement{}, err
	}
	return packagePlacementForSwitch(p, change, now)
}

func (p packageConfigPlacement) nodes(ctx context.Context, c *ent.Client) ([]uint64, error) {
	ids, err := packageConfigLineNodes(ctx, c, unionDNSIDs(p.currentLines, p.oldLines))
	return unionDNSIDs(ids, p.oldNodes), err
}

// A node can belong to both sides. Identical primaries collapse to one share.
func (p packageConfigPlacement) primariesAtNode(nodeID uint64, memberLines []uint64) []uint64 {
	var primaries []uint64
	if slices.ContainsFunc(memberLines, func(id uint64) bool { return slices.Contains(p.currentLines, id) }) {
		primaries = append(primaries, p.currentPrimary)
	}
	if p.oldPrimary != 0 && !slices.Contains(primaries, p.oldPrimary) &&
		(slices.Contains(p.oldNodes, nodeID) || slices.ContainsFunc(memberLines, func(id uint64) bool { return slices.Contains(p.oldLines, id) })) {
		primaries = append(primaries, p.oldPrimary)
	}
	return primaries
}

func userPackageConfigAtNode(ctx context.Context, c *ent.Client, nodeID, packageID uint64, owner uint32, now time.Time) (*ent.UserPackage, []uint64, error) {
	if owner == 0 {
		return nil, nil, biz.UserPackageError("NOT_FOUND")
	}
	p, err := readUserPackage(ctx, c, packageID, owner)
	if err != nil {
		return nil, nil, err
	}
	placement, err := readPackageConfigPlacement(ctx, c, p, now)
	if err != nil {
		return nil, nil, err
	}
	var memberLines []uint64
	err = c.LineMember.Query().Where(linemember.NodeIDEQ(nodeID), linemember.LineGroupIDIn(unionDNSIDs(placement.currentLines, placement.oldLines)...)).
		Select(linemember.FieldLineGroupID).Scan(ctx, &memberLines)
	if err != nil {
		return nil, nil, err
	}
	return p, placement.primariesAtNode(nodeID, memberLines), nil
}

// UserPackageConfig is called by a site/stream snapshot producer inside the
// config snapshot fence. Own reasons must come from the resource itself.
// U-037: until there are real resources, production bundles keep empty lists.
func UserPackageConfig(ctx context.Context, c *ent.Client, nodeID, packageID uint64, owner uint32, own []string, now time.Time) (placed bool, reasons []string, err error) {
	p, primaries, err := userPackageConfigAtNode(ctx, c, nodeID, packageID, owner, now)
	if err != nil || len(primaries) == 0 {
		return false, nil, err
	}
	return true, biz.PackageResourceReasons(own, packageEffectiveReasons(p, now)), nil
}

func packageEffectiveReasons(p *ent.UserPackage, now time.Time) []string {
	return biz.PackageReasons(p.DisableReasons, "EXPIRED", !now.Before(p.ExpiresAt))
}

func (r *UserPackageRepo) recordConfig(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, reason string) error {
	now := r.dns.Nodes.Now()
	placement, err := readPackageConfigPlacement(ctx, tx.Client(), p, now)
	if err != nil {
		return err
	}
	nodes, err := placement.deliveryNodes(ctx, tx.Client(), p.ID)
	if err != nil {
		return err
	}
	return RecordConfigChangeTx(ctx, tx, "user_package", p.ID, reason, nodes, now)
}
