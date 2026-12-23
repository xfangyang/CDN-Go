package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/middleware/idempotency"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type StoreOrderService struct{ S *StoreServices }

func (s *StoreOrderService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListOrderResponse, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.ListOrder(ctx, r, who.Identity.CustomerID)
	return out, s.S.Error(err)
}
func (s *StoreOrderService) Get(ctx context.Context, r *pb.GetOrderRequest) (*pb.Order, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.GetOrder(ctx, r.Id, who.Identity.CustomerID)
	return out, s.S.Error(err)
}
func (s *StoreOrderService) Create(ctx context.Context, r *pb.CreateOrderRequest) (*pb.Order, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Orders.Create(ctx, who.Identity, idempotency.Key(ctx), r)
	return out, s.S.Error(err)
}
func (s *StoreOrderService) SubmitProof(ctx context.Context, r *pb.SubmitOrderProofRequest) (*pb.Order, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Orders.Proof(ctx, who.Identity, idempotency.Key(ctx), r)
	return out, s.S.Error(err)
}
func (s *StoreOrderService) Cancel(ctx context.Context, r *pb.GetOrderRequest) (*pb.Order, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Orders.Cancel(ctx, who.Identity, idempotency.Key(ctx), r)
	return out, s.S.Error(err)
}
func (s *StoreOrderService) Claim(ctx context.Context, r *pb.ClaimActivationRequest) (*pb.ClaimActivationResponse, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := biz.ClaimActivation(ctx, s.S.Repo, who.Identity, r, s.S.Now().UTC(), s.S.CodeTTL)
	return out, s.S.Error(err)
}

// ClaimActivation gives a code for one of the customer's licences.
func (s *SelfService) ClaimActivation(ctx context.Context, r *pb.ClaimActivationRequest) (*pb.ClaimActivationResponse, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := biz.ClaimLicenseActivation(ctx, s.S.Repo, who.Identity, r, s.S.Now().UTC(), s.S.CodeTTL)
	return out, s.S.Error(err)
}

type StoreLicenseService struct{ S *StoreServices }

func (s *StoreLicenseService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListLicenseResponse, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.ListStoreLicense(ctx, r, who.Identity.CustomerID)
	return out, s.S.Error(err)
}
func (s *StoreLicenseService) Get(ctx context.Context, r *pb.GetLicenseRequest) (*pb.License, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.GetStoreLicense(ctx, r.Id, who.Identity.CustomerID)
	return out, s.S.Error(err)
}
