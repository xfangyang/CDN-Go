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

func (r *AdminRepo) ListMenu(ctx context.Context, req *paging.PagingRequest) (*pb.ListMenuResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "code", "path"}, SortFields: []string{"id", "code", "path"}, ProjectFields: []string{"id", "code", "path"}, UnsignedFields: map[string]int{"id": 64, "license_id": 64, "customer_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Menu, ent.Menu]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	repo := crud.NewRepository[ent.MenuQuery, ent.MenuSelect, ent.MenuCreate, ent.MenuCreateBulk, ent.MenuUpdate, ent.MenuUpdateOne, ent.MenuDelete, predicate.Menu, pb.Menu, ent.Menu](m)
	q := r.data.Client.Menu.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListMenuResponse{Items: ret.Items, Total: ret.Total}, nil
}
