package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func (r *AdminRepo) ListPermission(ctx context.Context, req *paging.PagingRequest) (*pb.ListPermissionResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "code", "name"}, SortFields: []string{"id", "code", "name"}, ProjectFields: []string{"id", "code", "name"}, UnsignedFields: map[string]int{"id": 64, "license_id": 64, "customer_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Permission, ent.Permission]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	repo := crud.NewRepository[ent.PermissionQuery, ent.PermissionSelect, ent.PermissionCreate, ent.PermissionCreateBulk, ent.PermissionUpdate, ent.PermissionUpdateOne, ent.PermissionDelete, predicate.Permission, pb.Permission, ent.Permission](m)
	q := r.data.Client.Permission.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListPermissionResponse{Items: ret.Items, Total: ret.Total}, nil
}
