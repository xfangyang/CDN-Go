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

func (r *AdminRepo) ListCheckEvent(ctx context.Context, req *paging.PagingRequest) (*pb.ListCheckEventResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "license_id", "result", "created_at"}, SortFields: []string{"id", "license_id", "result", "created_at"}, ProjectFields: []string{"id", "license_id", "result", "created_at"}, UnsignedFields: map[string]int{"id": 64, "license_id": 64, "customer_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.CheckEvent, ent.CheckEvent]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	repo := crud.NewRepository[ent.CheckEventQuery, ent.CheckEventSelect, ent.CheckEventCreate, ent.CheckEventCreateBulk, ent.CheckEventUpdate, ent.CheckEventUpdateOne, ent.CheckEventDelete, predicate.CheckEvent, pb.CheckEvent, ent.CheckEvent](m)
	q := r.data.Client.CheckEvent.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListCheckEventResponse{Items: ret.Items, Total: ret.Total}, nil
}
