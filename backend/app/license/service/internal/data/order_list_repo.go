package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/order"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func (r *StoreRepo) ListOrder(ctx context.Context, req *paging.PagingRequest, customer uint64) (*pb.ListOrderResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "number", "status", "customer_id", "created_at"}, SortFields: []string{"id", "number", "status", "customer_id", "created_at"}, UnsignedFields: map[string]int{"id": 64, "customer_id": 64, "account_id": 64, "template_id": 64}}
	var checked *paging.PagingRequest
	var err error
	if customer != 0 {
		policy.FilterFields = []string{"id", "number", "status", "created_at"}
		checked, err = prepareOwnedList(req, policy, customer)
	} else {
		checked, err = listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	}
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Order, ent.Order]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	m.AppendConverters(storeConverters())
	repo := crud.NewRepository[ent.OrderQuery, ent.OrderSelect, ent.OrderCreate, ent.OrderCreateBulk, ent.OrderUpdate, ent.OrderUpdateOne, ent.OrderDelete, predicate.Order, pb.Order, ent.Order](m)
	q := r.data.Client.Order.Query()
	if customer != 0 {
		q.Where(order.CustomerIDEQ(customer))
	}
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListOrderResponse{Items: ret.Items, Total: ret.Total}, nil
}
