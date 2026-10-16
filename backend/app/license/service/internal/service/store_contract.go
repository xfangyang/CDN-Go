package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/authorizer"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"time"
)

type StoreRepository interface {
	biz.ClaimRepository
	ListStoreMail(context.Context, *paging.PagingRequest) (*pb.ListStoreMailResponse, error)
	StoreSettings(context.Context) (*pb.StoreSetting, error)
	SaveStoreSettings(context.Context, uint64, *pb.StoreSetting) (*pb.StoreSetting, error)
	TestStoreMail(context.Context, uint64, string, time.Time) error
	CatalogPackages(context.Context) (*pb.ListStorePackageResponse, error)
	CatalogWallets(context.Context) (*pb.ListPaymentWalletResponse, error)
	ListPaymentWallet(context.Context, *paging.PagingRequest) (*pb.ListPaymentWalletResponse, error)
	SavePaymentWallet(context.Context, uint64, *pb.CreatePaymentWalletRequest, *pb.UpdatePaymentWalletRequest) (*pb.PaymentWallet, error)
	ListStorePackage(context.Context, *paging.PagingRequest) (*pb.ListStorePackageResponse, error)
	SaveStorePackage(context.Context, uint64, *pb.CreateStorePackageRequest, *pb.UpdateStorePackageRequest) (*pb.StorePackage, error)
	ListOrder(context.Context, *paging.PagingRequest, uint64) (*pb.ListOrderResponse, error)
	GetOrder(context.Context, uint64, uint64) (*pb.Order, error)
	ListStoreLicense(context.Context, *paging.PagingRequest, uint64) (*pb.ListLicenseResponse, error)
	GetStoreLicense(context.Context, uint64, uint64) (*pb.License, error)
	ListStoreAccount(context.Context, *paging.PagingRequest) (*pb.ListStoreAccountResponse, error)
	LinkStoreCustomer(context.Context, uint64, *pb.LinkStoreCustomerRequest) (*pb.StoreAccount, error)
}
type StoreServices struct {
	Repo        StoreRepository
	Auth        *biz.StoreAuth
	Orders      *biz.Orders
	SelfService *biz.SelfService
	Now         func() time.Time
	CodeTTL     time.Duration
	WakeMail    func(context.Context) error
	Report      func(error)
	Authorizer  *authorizer.Authorizer
}

func (s *StoreServices) Error(err error) error { return (&ClientService{report: s.Report}).Error(err) }
func (s *StoreServices) mailCommitted(ctx context.Context) {
	if s.WakeMail != nil {
		if err := s.WakeMail(ctx); err != nil && s.Report != nil {
			s.Report(err)
		}
	}
}

type storeIdentityKey struct{}
type storeSession struct {
	Principal auth.Principal
	Identity  biz.StoreIdentity
}

func WithStoreIdentity(ctx context.Context, p auth.Principal, who biz.StoreIdentity) context.Context {
	return context.WithValue(ctx, storeIdentityKey{}, storeSession{p, who})
}
func storeIdentity(ctx context.Context) (storeSession, error) {
	s, ok := ctx.Value(storeIdentityKey{}).(storeSession)
	if !ok || s.Identity.AccountID == 0 || s.Identity.CustomerID == 0 {
		return s, biz.AdminError("UNAUTHENTICATED")
	}
	return s, nil
}
func sourceIP(ctx context.Context) (string, error) {
	c, ok := ctx.Value(clientContextKey{}).(ClientContext)
	if !ok || c.SourceIP == "" {
		return "", biz.AdminError("INVALID_REQUEST")
	}
	return c.SourceIP, nil
}
