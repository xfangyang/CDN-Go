package data

import (
	"context"
	"math"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/trafficpack"
	"cdn-go/app/admin/service/internal/data/ent/upgradepack"

	"google.golang.org/protobuf/types/known/timestamppb"
)

type PackageEntitlementsRepo struct {
	nodes *NodeRepo
}

func NewPackageEntitlementsRepo(nodes *NodeRepo) *PackageEntitlementsRepo {
	return &PackageEntitlementsRepo{nodes: nodes}
}

func validatePackPlans(ctx context.Context, c *ent.Client, ids []uint64) error {
	if len(ids) == 0 {
		return nil
	}
	found, err := c.PackagePlan.Query().Where(packageplan.IDIn(ids...)).Count(ctx)
	if err != nil {
		return err
	}
	if found != len(ids) {
		return pb.ErrorPackageEntitlementsErrorReasonInvalidPlan("适用方案不存在")
	}
	return nil
}

func entitlementNotFound() error {
	return pb.ErrorPackageEntitlementsErrorReasonNotFound("升级包或流量包不存在")
}

func entitlementRevisionConflict() error {
	return pb.ErrorPackageEntitlementsErrorReasonConflictRevision("记录已更新，请刷新后重试")
}

func upgradePackType(kind string) pb.UpgradePackType {
	return pb.UpgradePackType(pb.UpgradePackType_value["UPGRADE_PACK_TYPE_"+kind])
}

func upgradePackDTO(row *ent.UpgradePack) *pb.UpgradePack {
	return &pb.UpgradePack{
		Id: row.ID, Name: row.Name, Price: row.Price.String(),
		Type: upgradePackType(string(row.Type)), Quantity: row.Quantity,
		PlanIds: row.PlanIds, Enabled: &row.Enabled, Revision: row.Revision,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func upgradePackRow(ctx context.Context, c *ent.Client, id uint64) (*ent.UpgradePack, error) {
	if !biz.ValidNodeID(id) {
		return nil, entitlementNotFound()
	}
	row, err := c.UpgradePack.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, entitlementNotFound()
	}
	return row, err
}

func (r *PackageEntitlementsRepo) GetUpgradePack(ctx context.Context, id uint64) (*pb.UpgradePack, error) {
	row, err := upgradePackRow(ctx, r.nodes.client, id)
	if err != nil {
		return nil, err
	}
	return upgradePackDTO(row), nil
}

func setUpgradePack(ctx context.Context, tx *ent.Tx, m *ent.UpgradePackMutation, d *pb.UpgradePack) error {
	if err := biz.ValidateUpgradeQuantity(d.GetType(), d.GetQuantity()); err != nil {
		return err
	}
	fields, err := biz.ValidatePackCatalog(d.GetName(), d.GetPrice(), d.GetPlanIds())
	if err != nil {
		return err
	}
	if err = validatePackPlans(ctx, tx.Client(), fields.PlanIDs); err != nil {
		return err
	}
	m.SetName(fields.Name)
	m.SetPrice(fields.Price)
	m.SetPlanIds(fields.PlanIDs)
	m.SetType(upgradepack.Type(strings.TrimPrefix(d.GetType().String(), "UPGRADE_PACK_TYPE_")))
	m.SetQuantity(d.GetQuantity())
	return nil
}

func (r *PackageEntitlementsRepo) CreateUpgradePack(ctx context.Context, req *pb.CreateUpgradePackRequest) (result *pb.UpgradePack, err error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("商品参数无效")
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		create := tx.UpgradePack.Create().SetEnabled(d.GetEnabled())
		if e := setUpgradePack(ctx, tx, create.Mutation(), d); e != nil {
			return e
		}
		row, e := create.Save(ctx)
		if e == nil {
			result = upgradePackDTO(row)
		}
		return e
	})
	return result, err
}

func (r *PackageEntitlementsRepo) changeUpgradePack(ctx context.Context, id, revision uint64,
	change func(context.Context, *ent.Tx, *ent.UpgradePack) (*ent.UpgradePack, error),
) (result *pb.UpgradePack, err error) {
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := upgradePackRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if row.Revision != revision || revision >= math.MaxInt64 {
			return entitlementRevisionConflict()
		}
		next, e := change(ctx, tx, row)
		if ent.IsNotFound(e) {
			return entitlementRevisionConflict()
		}
		if e == nil {
			result = upgradePackDTO(next)
		}
		return e
	})
	return result, err
}

func (r *PackageEntitlementsRepo) UpdateUpgradePack(ctx context.Context, req *pb.UpdateUpgradePackRequest) (*pb.UpgradePack, error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil || d.Enabled != nil {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("商品参数无效")
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "type", "quantity", "price", "plan_ids")
	if err != nil {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("请选择允许修改的商品字段").WithCause(err)
	}
	return r.changeUpgradePack(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.UpgradePack) (*ent.UpgradePack, error) {
		draft := upgradePackDTO(row)
		mergeNodeFields(draft, d, fields)
		update := tx.UpgradePack.UpdateOne(row).Where(upgradepack.RevisionEQ(row.Revision)).AddRevision(1)
		if e := setUpgradePack(ctx, tx, update.Mutation(), draft); e != nil {
			return nil, e
		}
		return update.Save(ctx)
	})
}

func (r *PackageEntitlementsRepo) SetUpgradePackEnabled(ctx context.Context, req *pb.ChangeUpgradePackStatusRequest, enabled bool) (*pb.UpgradePack, error) {
	return r.changeUpgradePack(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.UpgradePack) (*ent.UpgradePack, error) {
		if row.Enabled == enabled {
			return row, nil
		}
		return tx.UpgradePack.UpdateOne(row).Where(upgradepack.RevisionEQ(row.Revision)).SetEnabled(enabled).AddRevision(1).Save(ctx)
	})
}

func trafficPackDTO(row *ent.TrafficPack) *pb.TrafficPack {
	return &pb.TrafficPack{
		Id: row.ID, Name: row.Name, Price: row.Price.String(),
		TrafficBytes: row.TrafficBytes, ValidDays: row.ValidDays,
		PlanIds: row.PlanIds, Enabled: &row.Enabled, Revision: row.Revision,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func trafficPackRow(ctx context.Context, c *ent.Client, id uint64) (*ent.TrafficPack, error) {
	if !biz.ValidNodeID(id) {
		return nil, entitlementNotFound()
	}
	row, err := c.TrafficPack.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, entitlementNotFound()
	}
	return row, err
}

func (r *PackageEntitlementsRepo) GetTrafficPack(ctx context.Context, id uint64) (*pb.TrafficPack, error) {
	row, err := trafficPackRow(ctx, r.nodes.client, id)
	if err != nil {
		return nil, err
	}
	return trafficPackDTO(row), nil
}

func setTrafficPack(ctx context.Context, tx *ent.Tx, m *ent.TrafficPackMutation, d *pb.TrafficPack, now time.Time) error {
	if d.GetTrafficBytes() <= 0 {
		return pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("流量必须为正数")
	}
	if _, err := biz.TrafficPackExpiration(now, d.GetValidDays()); err != nil {
		return err
	}
	fields, err := biz.ValidatePackCatalog(d.GetName(), d.GetPrice(), d.GetPlanIds())
	if err != nil {
		return err
	}
	if err = validatePackPlans(ctx, tx.Client(), fields.PlanIDs); err != nil {
		return err
	}
	m.SetName(fields.Name)
	m.SetPrice(fields.Price)
	m.SetPlanIds(fields.PlanIDs)
	m.SetTrafficBytes(d.GetTrafficBytes())
	m.SetValidDays(d.GetValidDays())
	return nil
}

func (r *PackageEntitlementsRepo) CreateTrafficPack(ctx context.Context, req *pb.CreateTrafficPackRequest) (result *pb.TrafficPack, err error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("商品参数无效")
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		create := tx.TrafficPack.Create().SetEnabled(d.GetEnabled())
		if e := setTrafficPack(ctx, tx, create.Mutation(), d, r.nodes.Now()); e != nil {
			return e
		}
		row, e := create.Save(ctx)
		if e == nil {
			result = trafficPackDTO(row)
		}
		return e
	})
	return result, err
}

func (r *PackageEntitlementsRepo) changeTrafficPack(ctx context.Context, id, revision uint64,
	change func(context.Context, *ent.Tx, *ent.TrafficPack) (*ent.TrafficPack, error),
) (result *pb.TrafficPack, err error) {
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := trafficPackRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if row.Revision != revision || revision >= math.MaxInt64 {
			return entitlementRevisionConflict()
		}
		next, e := change(ctx, tx, row)
		if ent.IsNotFound(e) {
			return entitlementRevisionConflict()
		}
		if e == nil {
			result = trafficPackDTO(next)
		}
		return e
	})
	return result, err
}

func (r *PackageEntitlementsRepo) UpdateTrafficPack(ctx context.Context, req *pb.UpdateTrafficPackRequest) (*pb.TrafficPack, error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil || d.Enabled != nil {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("商品参数无效")
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "traffic_bytes", "valid_days", "price", "plan_ids")
	if err != nil {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("请选择允许修改的商品字段").WithCause(err)
	}
	return r.changeTrafficPack(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.TrafficPack) (*ent.TrafficPack, error) {
		draft := trafficPackDTO(row)
		mergeNodeFields(draft, d, fields)
		update := tx.TrafficPack.UpdateOne(row).Where(trafficpack.RevisionEQ(row.Revision)).AddRevision(1)
		if e := setTrafficPack(ctx, tx, update.Mutation(), draft, r.nodes.Now()); e != nil {
			return nil, e
		}
		return update.Save(ctx)
	})
}

func (r *PackageEntitlementsRepo) SetTrafficPackEnabled(ctx context.Context, req *pb.ChangeTrafficPackStatusRequest, enabled bool) (*pb.TrafficPack, error) {
	return r.changeTrafficPack(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.TrafficPack) (*ent.TrafficPack, error) {
		if row.Enabled == enabled {
			return row, nil
		}
		return tx.TrafficPack.UpdateOne(row).Where(trafficpack.RevisionEQ(row.Revision)).SetEnabled(enabled).AddRevision(1).Save(ctx)
	})
}
