package data

import (
	"context"
	"errors"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	appViewer "cdn-go/pkg/entgo/viewer"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

func (r *PackageUsageQueryRepo) AdminMonitor(ctx context.Context, packageID uint64) (*pb.AdminPackageMonitor, error) {
	return r.monitor(ctx, packageID, 0)
}

func (r *PackageUsageQueryRepo) UserMonitor(ctx context.Context, packageID uint64, owner uint32) (*pb.PackageMonitor, error) {
	if owner == 0 {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	result, err := r.monitor(ctx, packageID, owner)
	if err != nil {
		return nil, err
	}
	return result.Summary, nil
}

// Read ownership, current placement, applied versions and telemetry from the
// same snapshot. The audit driver exposes Tx but does not expose Ent BeginTx.
// U-082：同一只读快照核验归属、当前投放及采样。
func (r *PackageUsageQueryRepo) monitor(ctx context.Context, packageID uint64, owner uint32) (_ *pb.AdminPackageMonitor, err error) {
	store := r.configs.Store
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := store.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tx.Rollback()) }()
	client := tx.Client()
	if store.driver == "postgres" {
		if _, err = client.ExecContext(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY"); err != nil {
			return nil, err
		}
	}
	now := store.Now().UTC()
	pkg, err := readUserPackage(ctx, client, packageID, owner)
	if err != nil {
		return nil, err
	}
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return nil, err
	}
	if snapshot.BandwidthLimitBps < 0 {
		return nil, kerrors.InternalServer("PACKAGE_MONITOR_LIMIT_INVALID", "套餐带宽上限无效")
	}
	summary := &pb.PackageMonitor{Id: pkg.ID, Name: pkg.Name,
		ConnectionLimit: snapshot.ConnectionLimit, BandwidthLimitBps: uint64(snapshot.BandwidthLimitBps)}
	placements, err := r.monitorPlacements(ctx, client, pkg)
	if err != nil {
		return nil, err
	}
	return aggregatePackageMonitor(now, summary, placements)
}

func visitorEntryNodes(client *ent.Client) *ent.NodeQuery {
	return client.Node.Query().Where(node.DeletedAtIsNil(), node.StatusEQ(node.StatusENABLED), node.TypeEQ(node.TypeL1))
}

// U-083: inspect current primary/backup configuration targets and require an
// applied visitor-entry bundle with the real sold owner. DNS health and the
// presence of a heartbeat do not decide whether the resource is placed.
// 已投放的访客入口进入缺报判断，包括当前未上报的节点。
func (r *PackageUsageQueryRepo) monitorPlacements(ctx context.Context, client *ent.Client, pkg *ent.UserPackage) ([]packageMonitorNode, error) {
	if pkg.Status == userpackage.StatusDELETED {
		return nil, nil
	}
	var nodeIDs []uint64
	if err := client.LineMember.Query().Where(linemember.LineGroupIDIn(packageLineIDs(pkg)...)).
		Select(linemember.FieldNodeID).Scan(ctx, &nodeIDs); err != nil {
		return nil, err
	}
	if len(nodeIDs) == 0 {
		return nil, nil
	}
	nodes, err := visitorEntryNodes(client).Where(node.IDIn(nodeIDs...)).Order(node.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	placed := make([]packageMonitorNode, 0, len(nodes))
	for _, target := range nodes {
		applied, err := r.appliedConfig(ctx, client, target.ID, nil)
		if err != nil {
			return nil, err
		}
		if applied == nil || applied.nodeType != string(node.TypeL1) || applied.owners[pkg.ID] == 0 || applied.owners[pkg.ID] != pkg.UserID {
			continue
		}
		placement := packageMonitorNode{node: target}
		reported, err := client.NodeAgent.Query().Where(nodeagent.NodeIDEQ(target.ID),
			nodeagent.CredentialRevokedAtIsNil(), nodeagent.ReportedAppliedVersionEQ(applied.version)).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if reported {
			evidence, err := readPackageActivity(ctx, client, target.ID)
			if err != nil {
				return nil, err
			}
			if evidence != nil && evidence.ConfigVersion == applied.version && evidence.ConfigSha256 == applied.sha {
				placement.activity = evidence
			}
		}
		placed = append(placed, placement)
	}
	return placed, nil
}
