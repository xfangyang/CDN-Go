package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/template"
	"context"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func templateDTO(d *ent.Template) *pb.Template {
	m := mapper.NewCopierMapper[pb.Template, ent.Template]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	return m.ToDTO(d)
}
func (r *AdminRepo) GetTemplate(ctx context.Context, id uint64) (*pb.Template, error) {
	d, err := r.data.Client.Template.Get(ctx, id)
	if err != nil {
		return nil, readError(err)
	}
	return templateDTO(d), nil
}
func (r *AdminRepo) CreateTemplate(ctx context.Context, actor uint64, d *pb.Template) (result *pb.Template, err error) {
	if err = biz.ValidateTemplate(d); err != nil {
		return nil, err
	}
	if d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		row, err := tx.Template.Create().SetName(d.Name).SetDurationDays(d.DurationDays).SetNodeLimit(d.NodeLimit).SetGraceDays(d.GraceDays).SetOfflineLeaseHours(d.OfflineLeaseHours).SetFeatures(d.Features).SetEnabled(d.Enabled).Save(ctx)
		if err != nil {
			return err
		}
		result = templateDTO(row)
		return audit(ctx, tx, actor, "template:create", "", 0, 0, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (r *AdminRepo) UpdateTemplate(ctx context.Context, actor uint64, req *pb.UpdateTemplateRequest) (result *pb.Template, err error) {
	if req == nil || req.Data == nil || req.Id == 0 || req.Revision == 0 || req.UpdateMask == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	fields, err := biz.UpdateFields(req.UpdateMask.Paths, "name", "duration_days", "node_limit", "grace_days", "offline_lease_hours", "features", "enabled")
	if err != nil {
		return nil, err
	}
	if req.Data.Id != 0 && req.Data.Id != req.Id {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		old, err := tx.Template.Query().Where(template.IDEQ(req.Id)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		if old.Revision != req.Revision {
			return biz.AdminError("CONFLICT_REVISION")
		}
		d := req.Data
		u := tx.Template.UpdateOneID(req.Id).AddRevision(1)
		if fields["name"] {
			u.SetName(d.Name)
		}
		if fields["duration_days"] {
			u.SetDurationDays(d.DurationDays)
		}
		if fields["node_limit"] {
			u.SetNodeLimit(d.NodeLimit)
		}
		if fields["grace_days"] {
			u.SetGraceDays(d.GraceDays)
		}
		if fields["offline_lease_hours"] {
			u.SetOfflineLeaseHours(d.OfflineLeaseHours)
		}
		if fields["features"] {
			u.SetFeatures(d.Features)
		}
		if fields["enabled"] {
			u.SetEnabled(d.Enabled)
		}
		row, err := u.Save(ctx)
		if err != nil {
			return err
		}
		result = templateDTO(row)
		if err = biz.ValidateTemplate(result); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "template:update", "", 0, 0, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
