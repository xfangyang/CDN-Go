package data

import (
	"context"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
)

func packageLineIDs(p *ent.UserPackage) []uint64 {
	ids := []uint64{p.LineGroupID}
	if p.BackupLineGroupID != nil && *p.BackupLineGroupID != p.LineGroupID {
		ids = append(ids, *p.BackupLineGroupID)
	}
	return ids
}

// UserPackageConfig is called by a site/stream snapshot producer inside the
// config snapshot fence. Own reasons must come from the resource itself.
// U-037: until there are real resources, production bundles keep empty lists.
func UserPackageConfig(ctx context.Context, c *ent.Client, nodeID, packageID uint64, owner uint32, own []string, now time.Time) (placed bool, reasons []string, err error) {
	if owner == 0 {
		return false, nil, biz.UserPackageError("NOT_FOUND")
	}
	p, err := readUserPackage(ctx, c, packageID, owner)
	if err != nil {
		return false, nil, err
	}
	placed, err = c.LineMember.Query().Where(linemember.LineGroupIDIn(packageLineIDs(p)...), linemember.NodeIDEQ(nodeID)).Exist(ctx)
	if err != nil || !placed {
		return placed, nil, err
	}
	return true, biz.PackageResourceReasons(own, packageEffectiveReasons(p, now)), nil
}

func packageEffectiveReasons(p *ent.UserPackage, now time.Time) []string {
	return biz.PackageReasons(p.DisableReasons, "EXPIRED", !now.Before(p.ExpiresAt))
}

func (r *UserPackageRepo) recordConfig(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, reason string) error {
	var nodes []uint64
	err := tx.LineMember.Query().Where(linemember.LineGroupIDIn(packageLineIDs(p)...)).Select(linemember.FieldNodeID).Scan(ctx, &nodes)
	if err != nil {
		return err
	}
	return RecordConfigChangeTx(ctx, tx, "user_package", p.ID, reason, nodes, r.dns.Nodes.Now())
}
