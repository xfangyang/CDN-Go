package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/outbox"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func (r *StoreRepo) ListStoreMail(ctx context.Context, req *paging.PagingRequest) (*pb.ListStoreMailResponse, error) {
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: []string{"id", "status"}, SortFields: []string{"id", "status", "next_attempt_at"}, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.StoreMail, ent.Outbox]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	repo := crud.NewRepository[ent.OutboxQuery, ent.OutboxSelect, ent.OutboxCreate, ent.OutboxCreateBulk, ent.OutboxUpdate, ent.OutboxUpdateOne, ent.OutboxDelete, predicate.Outbox, pb.StoreMail, ent.Outbox](m)
	q := r.data.Client.Outbox.Query().Where(outbox.TopicEQ("mail"))
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListStoreMailResponse{Items: ret.Items, Total: ret.Total}, nil
}
