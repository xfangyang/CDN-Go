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

func (r *AdminRepo) ListRole(ctx context.Context, req *paging.PagingRequest) (*pb.ListRoleResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "code", "name"}, SortFields: []string{"id", "code", "name"}, ProjectFields: []string{"id", "code", "name"}, UnsignedFields: map[string]int{"id": 64, "license_id": 64, "customer_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Role, ent.Role]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	repo := crud.NewRepository[ent.RoleQuery, ent.RoleSelect, ent.RoleCreate, ent.RoleCreateBulk, ent.RoleUpdate, ent.RoleUpdateOne, ent.RoleDelete, predicate.Role, pb.Role, ent.Role](m)
	q := r.data.Client.Role.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListRoleResponse{Items: ret.Items, Total: ret.Total}, nil
}
