package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/order"
	"cdn-go/app/license/service/internal/data/ent/paymentwallet"
	"cdn-go/app/license/service/internal/data/ent/storepackage"
	"cdn-go/app/license/service/internal/data/ent/template"
	"cdn-go/pkg/money"
	"context"
)

func (r *StoreRepo) CatalogPackages(ctx context.Context) (*pb.ListStorePackageResponse, error) {
	rows, err := r.data.Client.StorePackage.Query().Where(storepackage.EnabledEQ(true), storepackage.PriceGT(money.Amount{}), storepackage.HasTemplateWith(template.EnabledEQ(true))).WithTemplate().Order(storepackage.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &pb.ListStorePackageResponse{Total: uint64(len(rows))}
	for _, row := range rows {
		out.Items = append(out.Items, packageDTO(row))
	}
	return out, nil
}
func (r *StoreRepo) CatalogWallets(ctx context.Context) (*pb.ListPaymentWalletResponse, error) {
	rows, err := r.data.Client.PaymentWallet.Query().Where(paymentwallet.EnabledEQ(true)).Order(paymentwallet.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &pb.ListPaymentWalletResponse{Total: uint64(len(rows))}
	for _, row := range rows {
		out.Items = append(out.Items, walletDTO(row))
	}
	return out, nil
}
func (r *StoreRepo) GetOrder(ctx context.Context, id, customer uint64) (*pb.Order, error) {
	if id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	q := r.data.Client.Order.Query().Where(order.IDEQ(id))
	if customer != 0 {
		q.Where(order.CustomerIDEQ(customer))
	}
	row, err := q.Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return orderDTO(row), nil
}
func (r *StoreRepo) GetStoreLicense(ctx context.Context, id, customer uint64) (*pb.License, error) {
	if id == 0 || customer == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	row, err := r.data.Client.License.Query().Where(license.IDEQ(id), license.CustomerIDEQ(customer)).Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	d := licenseDTO(row)
	if err = fillBinding(ctx, r.data.Client, d); err != nil {
		return nil, err
	}
	return d, nil
}
