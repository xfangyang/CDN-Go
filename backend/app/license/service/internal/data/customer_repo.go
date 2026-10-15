package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/customer"
	"context"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func customerDTO(d *ent.Customer) *pb.Customer {
	m := mapper.NewCopierMapper[pb.Customer, ent.Customer]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	return m.ToDTO(d)
}
func (r *AdminRepo) GetCustomer(ctx context.Context, id uint64) (*pb.Customer, error) {
	d, err := r.data.Client.Customer.Get(ctx, id)
	if err != nil {
		return nil, readError(err)
	}
	return customerDTO(d), nil
}
func (r *AdminRepo) CreateCustomer(ctx context.Context, actor uint64, d *pb.Customer) (result *pb.Customer, err error) {
	if err = biz.ValidateCustomer(d); err != nil {
		return nil, err
	}
	if d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		row, err := tx.Customer.Create().SetName(d.Name).SetEmail(d.Email).SetNotes(d.Notes).Save(ctx)
		if err != nil {
			return err
		}
		result = customerDTO(row)
		return audit(ctx, tx, actor, "customer:create", "", 0, row.ID, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (r *AdminRepo) UpdateCustomer(ctx context.Context, actor uint64, req *pb.UpdateCustomerRequest) (result *pb.Customer, err error) {
	if req == nil || req.Data == nil || req.Id == 0 || req.Revision == 0 || req.UpdateMask == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	fields, err := biz.UpdateFields(req.UpdateMask.Paths, "name", "email", "notes")
	if err != nil {
		return nil, err
	}
	if req.Data.Id != 0 && req.Data.Id != req.Id {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		old, err := tx.Customer.Query().Where(customer.IDEQ(req.Id)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		if old.Revision != req.Revision {
			return biz.AdminError("CONFLICT_REVISION")
		}
		d := req.Data
		u := tx.Customer.UpdateOneID(req.Id).AddRevision(1)
		if fields["name"] {
			u.SetName(d.Name)
		}
		if fields["email"] {
			u.SetEmail(d.Email)
		}
		if fields["notes"] {
			u.SetNotes(d.Notes)
		}
		row, err := u.Save(ctx)
		if err != nil {
			return err
		}
		result = customerDTO(row)
		if err = biz.ValidateCustomer(result); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "customer:update", "", 0, row.ID, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
