package data

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"

	"google.golang.org/protobuf/types/known/timestamppb"
)

type PackageRepo struct {
	nodes *NodeRepo
	lines *LineGroupRepo
}

func NewPackageRepo(lines *LineGroupRepo) *PackageRepo {
	return &PackageRepo{nodes: lines.DNS.Nodes, lines: lines}
}

func packageGroupDTO(row *ent.PackageGroup) *pb.PackageGroup {
	return &pb.PackageGroup{
		Id: row.ID, Name: &row.Name, Sort: &row.Sort, Visible: &row.Visible,
		Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func packageGroupRow(ctx context.Context, c *ent.Client, id uint64) (*ent.PackageGroup, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.PackageCatalogError("NOT_FOUND")
	}
	row, err := c.PackageGroup.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.PackageCatalogError("NOT_FOUND")
	}
	return row, err
}

func (r *PackageRepo) GetGroup(ctx context.Context, id uint64) (*pb.PackageGroup, error) {
	row, err := packageGroupRow(ctx, r.nodes.client, id)
	if err != nil {
		return nil, err
	}
	return packageGroupDTO(row), nil
}

func (r *PackageRepo) CreateGroup(ctx context.Context, req *pb.CreatePackageGroupRequest) (result *pb.PackageGroup, err error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, biz.PackageCatalogError("INVALID_REQUEST")
	}
	name, err := biz.PackageName(d.GetName())
	if err != nil {
		return nil, err
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		create := tx.PackageGroup.Create().SetName(name).SetSort(d.GetSort())
		if d.Visible != nil {
			create.SetVisible(d.GetVisible())
		}
		row, saveErr := create.Save(ctx)
		if saveErr != nil {
			return saveErr
		}
		result = packageGroupDTO(row)
		return nil
	})
	return result, err
}

func (r *PackageRepo) UpdateGroup(ctx context.Context, req *pb.UpdatePackageGroupRequest) (result *pb.PackageGroup, err error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, biz.PackageCatalogError("INVALID_REQUEST")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "name", "sort", "visible")
	if err != nil {
		return nil, biz.PackageCatalogError("INVALID_REQUEST").WithCause(err)
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, getErr := packageGroupRow(ctx, tx.Client(), req.GetId())
		if getErr != nil {
			return getErr
		}
		if req.GetRevision() != row.Revision {
			return biz.PackageCatalogError("CONFLICT_REVISION")
		}
		merged := packageGroupDTO(row)
		mergeNodeFields(merged, d, fields)
		name, nameErr := biz.PackageName(merged.GetName())
		if nameErr != nil {
			return nameErr
		}
		saved, saveErr := tx.PackageGroup.UpdateOne(row).SetName(name).
			SetSort(merged.GetSort()).SetVisible(merged.GetVisible()).AddRevision(1).Save(ctx)
		if saveErr != nil {
			return saveErr
		}
		result = packageGroupDTO(saved)
		return nil
	})
	return result, err
}

// DeleteGroup fences a zero-reference deletion against plan creation and regrouping (U-067).
func (r *PackageRepo) DeleteGroup(ctx context.Context, req *pb.DeletePackageGroupRequest) error {
	if !req.GetConfirmed() {
		return biz.PackageCatalogError("CONFIRMATION_REQUIRED")
	}
	return r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := packageGroupRow(ctx, tx.Client(), req.GetId())
		if err != nil {
			return err
		}
		if req.GetRevision() != row.Revision {
			return biz.PackageCatalogError("CONFLICT_REVISION")
		}
		used, err := tx.PackagePlan.Query().Where(packageplan.GroupIDEQ(row.ID)).Exist(ctx)
		if err != nil {
			return err
		}
		if used {
			return biz.PackageCatalogError("GROUP_IN_USE")
		}
		return tx.PackageGroup.DeleteOne(row).Exec(ctx)
	})
}
