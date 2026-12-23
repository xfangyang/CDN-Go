package data

import (
	"context"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/site"
)

// siteL2 answers which second-layer pool a website goes through and who is in it. The site's
// own choice wins over its package line's; a plan without L2 uses none. / §9.4, M4-06
func siteL2(ctx context.Context, c *ent.Client, p *ent.UserPackage, own uint64) (uint64, []uint64, error) {
	snapshot, err := soldPackageBaseSnapshot(p)
	if err != nil || !snapshot.GetL2() {
		return 0, nil, err
	}
	if own == 0 {
		line, err := c.LineGroup.Get(ctx, p.LineGroupID)
		if err != nil {
			return 0, nil, err
		}
		own = line.L2ConfigID
	}
	if own == 0 {
		return 0, nil, nil
	}
	members, err := l2Members(ctx, c, []uint64{own})
	return own, members, err
}

func l2Members(ctx context.Context, c *ent.Client, configs []uint64) ([]uint64, error) {
	var ids []uint64
	if len(configs) == 0 {
		return ids, nil
	}
	err := c.L2Member.Query().Where(l2member.L2ConfigIDIn(configs...)).Select(l2member.FieldNodeID).Scan(ctx, &ids)
	return ids, err
}

// lineL2Members are the second-layer nodes behind the pools these lines select. Publication
// includes them whatever the plan allows, so a withdrawn permission reaches them too.
func lineL2Members(ctx context.Context, c *ent.Client, groups []uint64) ([]uint64, error) {
	lines, err := c.LineGroup.Query().Where(linegroup.IDIn(groups...), linegroup.L2ConfigIDGT(0)).All(ctx)
	if err != nil {
		return nil, err
	}
	configs := make([]uint64, 0, len(lines))
	for _, line := range lines {
		configs = append(configs, line.L2ConfigID)
	}
	return l2Members(ctx, c, configs)
}

// packageDeliveryLineNodes is every node that needs the configuration of these lines' websites:
// the line members and the second-layer nodes behind them.
func packageDeliveryLineNodes(ctx context.Context, c *ent.Client, groups []uint64) ([]uint64, error) {
	ids, err := packageConfigLineNodes(ctx, c, groups)
	if err != nil {
		return nil, err
	}
	behind, err := lineL2Members(ctx, c, groups)
	return unionDNSIDs(ids, behind), err
}

// deliveryNodes is nodes() plus the second layer, including pools a website picked itself.
// Usage monitoring keeps using nodes(): it counts entry nodes only. / U-083
func (p packageConfigPlacement) deliveryNodes(ctx context.Context, c *ent.Client, packageID uint64) ([]uint64, error) {
	ids, err := p.nodes(ctx, c)
	if err != nil {
		return nil, err
	}
	behind, err := lineL2Members(ctx, c, unionDNSIDs(p.currentLines, p.oldLines))
	if err != nil {
		return nil, err
	}
	rows, err := c.Site.Query().Where(site.UserPackageIDEQ(packageID), site.L2ConfigIDGT(0)).All(ctx)
	if err != nil {
		return nil, err
	}
	configs := make([]uint64, 0, len(rows))
	for _, row := range rows {
		configs = append(configs, row.L2ConfigID)
	}
	own, err := l2Members(ctx, c, configs)
	return unionDNSIDs(ids, unionDNSIDs(behind, own)), err
}
