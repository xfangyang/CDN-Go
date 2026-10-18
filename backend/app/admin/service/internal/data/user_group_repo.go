package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/usergroup"
	"context"
	"fmt"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func groupDTO(g *ent.UserGroup) *pb.UserGroup {
	return &pb.UserGroup{Id: g.ID, Name: &g.Name, IsDefault: g.IsDefault, Remark: &g.Remark, Revision: g.Revision, CreatedAt: timestamppb.New(g.CreatedAt), UpdatedAt: timestamppb.New(g.UpdatedAt)}
}
func (r *CustomerRepo) GetGroup(ctx context.Context, id uint64) (*pb.UserGroup, error) {
	g, err := r.client.UserGroup.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return groupDTO(g), nil
}
func (r *CustomerRepo) CreateGroup(ctx context.Context, req *pb.CreateUserGroupRequest) (*pb.UserGroup, error) {
	if req == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	if err := biz.ValidateUserGroup(req.Data); err != nil {
		return nil, err
	}
	g, err := r.client.UserGroup.Create().SetName(req.Data.GetName()).SetRemark(req.Data.GetRemark()).Save(ctx)
	if ent.IsConstraintError(err) {
		return nil, biz.CustomerError("CONFLICT")
	}
	if err != nil {
		return nil, err
	}
	return groupDTO(g), nil
}
func (r *CustomerRepo) UpdateGroup(ctx context.Context, req *pb.UpdateUserGroupRequest) (result *pb.UserGroup, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "name", "remark")
	if err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.registrationRow(ctx, tx, true); e != nil {
			return e
		}
		g, e := tx.UserGroup.Get(ctx, req.Id)
		if ent.IsNotFound(e) {
			return biz.CustomerError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if g.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		d := groupDTO(g)
		d.IsDefault = false
		if fields["name"] {
			d.Name = req.Data.Name
		}
		if fields["remark"] {
			d.Remark = req.Data.Remark
		}
		if e = biz.ValidateUserGroup(d); e != nil {
			return e
		}
		count, e := tx.UserGroup.Update().Where(usergroup.IDEQ(g.ID), usergroup.RevisionEQ(req.Revision)).SetName(d.GetName()).SetRemark(d.GetRemark()).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if count != 1 {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		g, e = tx.UserGroup.Get(ctx, g.ID)
		if e == nil {
			result = groupDTO(g)
		}
		return e
	})
	return result, err
}
func (r *CustomerRepo) DeleteGroup(ctx context.Context, id uint64) error {
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, err := r.registrationRow(ctx, tx, true); err != nil {
			return err
		}
		g, err := tx.UserGroup.Get(ctx, id)
		if ent.IsNotFound(err) {
			return biz.CustomerError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		member, err := tx.CustomerProfile.Query().Where(customerprofile.UserGroupIDEQ(id)).Exist(ctx)
		if err != nil {
			return err
		}
		if g.IsDefault || member {
			return biz.CustomerError("GROUP_IN_USE")
		}
		return tx.UserGroup.DeleteOneID(id).Exec(ctx)
	})
}
func (r *CustomerRepo) SetDefaultGroup(ctx context.Context, req *pb.SetDefaultUserGroupRequest) (result *pb.UserGroup, err error) {
	if req == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		settings, e := r.registrationRow(ctx, tx, true)
		if e != nil {
			return e
		}
		current, e := registrationDTO(settings)
		if e != nil {
			return e
		}
		g, e := tx.UserGroup.Get(ctx, req.Id)
		if ent.IsNotFound(e) {
			return biz.CustomerError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if g.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		if g.IsDefault {
			result = groupDTO(g)
			return nil
		}
		if _, e = tx.UserGroup.Update().Where(usergroup.IsDefaultEQ(true)).SetIsDefault(false).AddRevision(1).Save(ctx); e != nil {
			return e
		}
		g, e = tx.UserGroup.UpdateOneID(g.ID).SetIsDefault(true).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = tx.CDNSetting.UpdateOneID(settings.ID).AddRevision(1).SetValueJSON(map[string]any{"enabled": current.Enabled, "default_group_id": fmt.Sprint(g.ID)}).Exec(ctx); e != nil {
			return e
		}
		result = groupDTO(g)
		return nil
	})
	return result, err
}
