package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/license"
	"context"
	"strconv"
)

func uintString(n uint64) string { return strconv.FormatUint(n, 10) }
func (r *AdminRepo) GetLicense(ctx context.Context, id uint64) (*pb.License, error) {
	l, err := r.data.Client.License.Get(ctx, id)
	if err != nil {
		return nil, readError(err)
	}
	d := licenseDTO(l)
	if err = fillBinding(ctx, r.data.Client, d); err != nil {
		return nil, err
	}
	return d, nil
}
func (r *AdminRepo) Overview(ctx context.Context) (*pb.OverviewResponse, error) {
	c := r.data.Client
	out := &pb.OverviewResponse{}
	queries := []func(context.Context) (int, error){c.Customer.Query().Count, c.License.Query().Count, c.License.Query().Where(license.StatusEQ(license.StatusACTIVE)).Count, c.License.Query().Where(license.StatusEQ(license.StatusSUSPENDED)).Count, c.License.Query().Where(license.StatusEQ(license.StatusREVOKED)).Count, c.Binding.Query().Where(binding.ReleasedAtIsNil()).Count}
	values := []*uint64{&out.Customers, &out.Licenses, &out.Active, &out.Suspended, &out.Revoked, &out.Bound}
	for i, q := range queries {
		v, err := q(ctx)
		if err != nil {
			return nil, err
		}
		*values[i] = uint64(v)
	}
	return out, nil
}
