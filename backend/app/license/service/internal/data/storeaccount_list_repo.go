package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/app/license/service/internal/data/ent/storeaccount"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func (r *StoreRepo) ListStoreAccount(ctx context.Context, req *paging.PagingRequest) (*pb.ListStoreAccountResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "email", "customer_id", "account_id"}, SortFields: []string{"id", "email", "customer_id", "account_id"}, UnsignedFields: map[string]int{"id": 64, "customer_id": 64, "account_id": 64, "template_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.StoreAccount, ent.StoreAccount]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	m.AppendConverters(storeConverters())
	repo := crud.NewRepository[ent.StoreAccountQuery, ent.StoreAccountSelect, ent.StoreAccountCreate, ent.StoreAccountCreateBulk, ent.StoreAccountUpdate, ent.StoreAccountUpdateOne, ent.StoreAccountDelete, predicate.StoreAccount, pb.StoreAccount, ent.StoreAccount](m)
	q := r.data.Client.StoreAccount.Query()
	q.WithAccount()
	_ = storeaccount.FieldID
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	for _, d := range ret.Items {
		a, err := r.data.Client.Account.Get(ctx, d.AccountId)
		if err != nil {
			return nil, err
		}
		d.TotpEnabled = a.TotpCiphertext != nil
	}
	return &pb.ListStoreAccountResponse{Items: ret.Items, Total: ret.Total}, nil
}
