package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/installtoken"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/sitedefault"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type AreaRepo struct{ store *NodeRepo }

func NewAreaRepo(store *NodeRepo) *AreaRepo { return &AreaRepo{store: store} }
func areaDTO(a *ent.Area) *pb.Area {
	return &pb.Area{Id: a.ID, Name: &a.Name, Enabled: &a.Enabled, L2ProbePort: &a.L2ProbePort, IsOverseas: &a.IsOverseas, Sort: &a.Sort, Revision: a.Revision, CreatedAt: timestamppb.New(a.CreatedAt), UpdatedAt: timestamppb.New(a.UpdatedAt)}
}
func (r *AreaRepo) Get(ctx context.Context, id uint64) (*pb.Area, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	row, err := r.store.client.Area.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return areaDTO(row), nil
}
func (r *AreaRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListAreasResponse, error) {
	fields := []string{"id", "name", "enabled", "l2_probe_port", "is_overseas", "sort", "created_at", "updated_at"}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "l2_probe_port": 32, "sort": 32}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	if err = validateNodeIDFilters(checked); err != nil {
		return nil, err
	}
	repo := crud.NewRepository[ent.AreaQuery, ent.AreaSelect, ent.AreaCreate, ent.AreaCreateBulk, ent.AreaUpdate, ent.AreaUpdateOne, ent.AreaDelete, predicate.Area, pb.Area, ent.Area](mapper.NewCopierMapper[pb.Area, ent.Area]())
	q := r.store.client.Area.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	result := &pb.ListAreasResponse{Total: ret.Total, Items: []*pb.Area{}}
	for _, item := range ret.Items {
		d, e := r.Get(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}
func (r *AreaRepo) Create(ctx context.Context, req *pb.CreateAreaRequest) (result *pb.Area, err error) {
	if req == nil || req.Data == nil || req.Data.Id != 0 || req.Data.Revision != 0 || req.Data.CreatedAt != nil || req.Data.UpdatedAt != nil {
		return nil, biz.NodeError("INVALID_REQUEST")
	}
	d := req.Data
	if d.Enabled == nil {
		d.Enabled = trans.Ptr(true)
	}
	if d.L2ProbePort == nil {
		d.L2ProbePort = trans.Ptr(uint32(80))
	}
	if err = biz.ValidateArea(d); err != nil {
		return nil, err
	}
	err = r.store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := tx.Area.Create().SetName(d.GetName()).SetEnabled(d.GetEnabled()).SetL2ProbePort(d.GetL2ProbePort()).SetIsOverseas(d.GetIsOverseas()).SetSort(d.GetSort()).Save(ctx)
		if e == nil {
			result = areaDTO(row)
		}
		return e
	})
	return result, err
}
func (r *AreaRepo) Update(ctx context.Context, req *pb.UpdateAreaRequest) (result *pb.Area, err error) {
	if req == nil || req.Data == nil || !biz.ValidNodeID(req.Id) || req.Data.Id != 0 || req.Data.Revision != 0 || req.Data.CreatedAt != nil || req.Data.UpdatedAt != nil {
		return nil, biz.NodeError("INVALID_REQUEST")
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "enabled", "l2_probe_port", "is_overseas", "sort")
	if err != nil {
		return nil, err
	}
	err = r.store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := tx.Area.Get(ctx, req.Id)
		if ent.IsNotFound(e) {
			return biz.NodeError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.NodeError("CONFLICT_REVISION")
		}
		d := areaDTO(row)
		mergeNodeFields(d, req.Data, fields)
		if e = biz.ValidateArea(d); e != nil {
			return e
		}
		row, e = tx.Area.UpdateOne(row).SetName(d.GetName()).SetEnabled(d.GetEnabled()).SetL2ProbePort(d.GetL2ProbePort()).SetIsOverseas(d.GetIsOverseas()).SetSort(d.GetSort()).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		ids, e := tx.Node.Query().Where(node.AreaIDEQ(row.ID), node.DeletedAtIsNil()).IDs(ctx)
		if e != nil {
			return e
		}
		if e = RecordConfigChangeTx(ctx, tx, "area", row.ID, "AREA_UPDATED", ids, r.store.Now()); e != nil {
			return e
		}
		if e = recordL2InventoryChangeTx(ctx, tx, "area", row.ID, "L2_AREA_UPDATED", r.store.Now()); e != nil {
			return e
		}
		result = areaDTO(row)
		return nil
	})
	return result, err
}
func (r *AreaRepo) Delete(ctx context.Context, id uint64) error {
	if !biz.ValidNodeID(id) {
		return biz.NodeError("NOT_FOUND")
	}
	return r.store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := tx.Area.Get(ctx, id); ent.IsNotFound(e) {
			return biz.NodeError("NOT_FOUND")
		} else if e != nil {
			return e
		}
		if e := protectL2AreaDeletion(ctx, tx.Client(), id); e != nil {
			return e
		}
		usedByPlan, e := tx.PackagePlan.Query().Where(packageplan.AreaIDEQ(id)).Exist(ctx)
		if e != nil {
			return e
		}
		if usedByPlan {
			return biz.NodeError("AREA_IN_USE")
		}
		used, e := tx.Node.Query().Where(node.AreaIDEQ(id), node.DeletedAtIsNil()).Exist(ctx)
		if e != nil {
			return e
		}
		if used {
			return biz.NodeError("AREA_IN_USE")
		}
		used, e = tx.InstallToken.Query().Where(installtoken.AreaIDEQ(id), installtoken.ConsumedAtIsNil(), installtoken.ExpiresAtGT(r.store.Now())).Exist(ctx)
		if e != nil {
			return e
		}
		if used {
			return biz.NodeError("AREA_IN_USE")
		}
		for _, check := range r.store.References {
			if e = check.CheckAreaDeletion(ctx, tx.Client(), id); e != nil {
				return e
			}
		}
		// The area's 默认设置 template goes with it. / R-SITE-02
		if _, e = tx.SiteDefault.Delete().Where(sitedefault.ScopeEQ(sitedefault.ScopeAREA), sitedefault.ScopeIDEQ(id)).Exec(ctx); e != nil {
			return e
		}
		return tx.Area.DeleteOneID(id).Exec(ctx)
	})
}
