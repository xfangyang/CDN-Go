package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/app/license/service/internal/data/ent/storepackage"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func (r *StoreRepo) ListStorePackage(ctx context.Context, req *paging.PagingRequest) (*pb.ListStorePackageResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "name", "enabled", "template_id"}, SortFields: []string{"id", "name", "enabled", "template_id"}, UnsignedFields: map[string]int{"id": 64, "customer_id": 64, "account_id": 64, "template_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.StorePackage, ent.StorePackage]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	m.AppendConverters(storeConverters())
	repo := crud.NewRepository[ent.StorePackageQuery, ent.StorePackageSelect, ent.StorePackageCreate, ent.StorePackageCreateBulk, ent.StorePackageUpdate, ent.StorePackageUpdateOne, ent.StorePackageDelete, predicate.StorePackage, pb.StorePackage, ent.StorePackage](m)
	q := r.data.Client.StorePackage.Query()
	q.WithTemplate()
	_ = storepackage.FieldID
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	for _, d := range ret.Items {
		row, err := r.data.Client.StorePackage.Query().Where(storepackage.IDEQ(d.Id)).WithTemplate().Only(ctx)
		if err != nil {
			return nil, err
		}
		fillStorePackage(d, row.Edges.Template)
	}
	return &pb.ListStorePackageResponse{Items: ret.Items, Total: ret.Total}, nil
}
