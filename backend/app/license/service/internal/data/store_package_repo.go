package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/storepackage"
	"context"
)

func fillStorePackage(d *pb.StorePackage, t *ent.Template) {
	if t != nil {
		d.DurationDays = uint32(t.DurationDays)
		d.NodeLimit = uint32(t.NodeLimit)
		d.GraceDays = uint32(t.GraceDays)
		d.OfflineLeaseHours = uint32(t.OfflineLeaseHours)
		d.Features = t.Features
	}
}
func packageDTO(p *ent.StorePackage) *pb.StorePackage {
	d := &pb.StorePackage{Id: p.ID, Revision: p.Revision, Name: p.Name, TemplateId: p.TemplateID, Price: p.Price.String(), Currency: string(p.Currency), Enabled: p.Enabled}
	fillStorePackage(d, p.Edges.Template)
	return d
}
func (r *StoreRepo) SaveStorePackage(ctx context.Context, actor uint64, create *pb.CreateStorePackageRequest, update *pb.UpdateStorePackageRequest) (result *pb.StorePackage, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		var row *ent.StorePackage
		if create != nil {
			d := create.Data
			if d == nil || d.Id != 0 || d.Revision != 0 {
				return biz.AdminError("INVALID_REQUEST")
			}
			if e := biz.ValidateStorePackage(d); e != nil {
				return e
			}
			if _, e := tx.Template.Get(ctx, d.TemplateId); e != nil {
				return readError(e)
			}
			a, e := biz.StoreAmount(d.Price)
			if e != nil {
				return e
			}
			row, e = tx.StorePackage.Create().SetName(d.Name).SetTemplateID(d.TemplateId).SetPrice(a).SetEnabled(d.Enabled).Save(ctx)
			if e != nil {
				return e
			}
		} else {
			if update == nil || update.Id == 0 || update.Revision == 0 || update.Data == nil || update.UpdateMask == nil {
				return biz.AdminError("INVALID_REQUEST")
			}
			fields, e := biz.UpdateFields(update.UpdateMask.Paths, "name", "template_id", "price", "enabled")
			if e != nil {
				return e
			}
			old, e := tx.StorePackage.Query().Where(storepackage.IDEQ(update.Id)).ForUpdate().Only(ctx)
			if e != nil {
				return readError(e)
			}
			if old.Revision != update.Revision {
				return biz.AdminError("CONFLICT_REVISION")
			}
			d := packageDTO(old)
			if fields["name"] {
				d.Name = update.Data.Name
			}
			if fields["template_id"] {
				d.TemplateId = update.Data.TemplateId
			}
			if fields["price"] {
				d.Price = update.Data.Price
			}
			if fields["enabled"] {
				d.Enabled = update.Data.Enabled
			}
			if e = biz.ValidateStorePackage(d); e != nil {
				return e
			}
			if _, e = tx.Template.Get(ctx, d.TemplateId); e != nil {
				return readError(e)
			}
			a, e := biz.StoreAmount(d.Price)
			if e != nil {
				return e
			}
			row, e = tx.StorePackage.UpdateOneID(old.ID).SetName(d.Name).SetTemplateID(d.TemplateId).SetPrice(a).SetEnabled(d.Enabled).AddRevision(1).Save(ctx)
			if e != nil {
				return e
			}
		}
		result = packageDTO(row)
		return audit(ctx, tx, actor, "store:package", "", 0, 0, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
