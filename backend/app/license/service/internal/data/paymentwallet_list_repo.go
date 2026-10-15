package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/paymentwallet"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

func (r *StoreRepo) ListPaymentWallet(ctx context.Context, req *paging.PagingRequest) (*pb.ListPaymentWalletResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "name", "enabled"}, SortFields: []string{"id", "name", "enabled"}, UnsignedFields: map[string]int{"id": 64, "customer_id": 64, "account_id": 64, "template_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.PaymentWallet, ent.PaymentWallet]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	m.AppendConverters(storeConverters())
	repo := crud.NewRepository[ent.PaymentWalletQuery, ent.PaymentWalletSelect, ent.PaymentWalletCreate, ent.PaymentWalletCreateBulk, ent.PaymentWalletUpdate, ent.PaymentWalletUpdateOne, ent.PaymentWalletDelete, predicate.PaymentWallet, pb.PaymentWallet, ent.PaymentWallet](m)
	q := r.data.Client.PaymentWallet.Query()
	_ = paymentwallet.FieldID
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListPaymentWalletResponse{Items: ret.Items, Total: ret.Total}, nil
}
