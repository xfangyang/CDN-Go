package data

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2config"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/pkg/l2policy"
)

func requireL2Config(ctx context.Context, c *ent.Client, id uint64) error {
	if id == 0 {
		return nil
	}
	row, e := l2ConfigRow(ctx, c, id)
	if e != nil {
		return e
	}
	return requireNodeArea(ctx, c, row.AreaID, true)
}

// U-065: references cannot silently change node type or disappear during lifecycle deletion.
func protectL2NodeType(ctx context.Context, c *ent.Client, id uint64, typ string) error {
	if typ == "L2" {
		return nil
	}
	return protectL2NodeDeletion(ctx, c, id)
}
func protectL2NodeDeletion(ctx context.Context, c *ent.Client, id uint64) error {
	used, e := c.L2Member.Query().Where(l2member.NodeIDEQ(id)).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.L2Error("NODE_IN_USE")
	}
	return nil
}
func protectL2AreaDeletion(ctx context.Context, c *ent.Client, id uint64) error {
	used, e := c.L2Config.Query().Where(l2config.AreaIDEQ(id)).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.NodeError("AREA_IN_USE")
	}
	conditions, e := c.L2Condition.Query().All(ctx)
	if e != nil {
		return e
	}
	for _, condition := range conditions {
		expr, e := l2policy.ParseExpression([]byte(condition.ExpressionJSON))
		if e != nil {
			return biz.L2Error("INVALID_EXPRESSION")
		}
		if slices.Contains(expr.AreaIDs(), strconv.FormatUint(id, 10)) {
			return biz.NodeError("AREA_IN_USE")
		}
	}
	return nil
}

// Every L2 snapshot contains shared inventory and explicit L1 source addresses. Join its write fence.
func recordL2InventoryChangeTx(ctx context.Context, tx *ent.Tx, resource string, id uint64, reason string, now time.Time) error {
	exists, e := tx.L2Config.Query().Exist(ctx)
	if e != nil {
		return e
	}
	if !exists {
		return nil
	}
	ids, e := tx.Node.Query().Where(node.DeletedAtIsNil(), node.TypeNotNil(), node.StatusEQ(node.StatusENABLED)).IDs(ctx)
	if e != nil {
		return e
	}
	return RecordConfigChangeTx(ctx, tx, resource, id, reason, ids, now)
}

// New website shapes must install a real reference source before config deletion is allowed.
func checkL2FutureReferences(ctx context.Context, c *ent.Client, driver string) error {
	query := "SELECT name FROM sqlite_master WHERE type='table'"
	if driver == "postgres" {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema()"
	}
	rows, e := c.QueryContext(ctx, query)
	if e != nil {
		return e
	}
	var names []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			_ = rows.Close()
			return e
		}
		if strings.HasPrefix(name, "cdn_site") {
			names = append(names, name)
		}
	}
	e = rows.Err()
	_ = rows.Close()
	if e != nil {
		return e
	}
	for _, name := range names {
		counts, e := c.QueryContext(ctx, "SELECT COUNT(*) FROM \""+strings.ReplaceAll(name, "\"", "\"\"")+"\"")
		if e != nil {
			return e
		}
		var count int64
		if counts.Next() {
			e = counts.Scan(&count)
		}
		if e == nil {
			e = counts.Err()
		}
		_ = counts.Close()
		if e != nil {
			return e
		}
		if count > 0 {
			return biz.L2Error("REFERENCE_UNAVAILABLE")
		}
	}
	return nil
}

// R-L2-04: lines publish their members to visitors and an L2 node only answers
// L1 nodes, so a node that is in a line cannot become L2.
func requireOutsideLines(ctx context.Context, c *ent.Client, ids ...uint64) error {
	used, e := c.LineMember.Query().Where(linemember.NodeIDIn(ids...)).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.NodeError("LINE_MEMBER")
	}
	return nil
}
