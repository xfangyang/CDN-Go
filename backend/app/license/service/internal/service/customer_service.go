package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type CustomerService struct{ S *SellerServices }

func (s *CustomerService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListCustomerResponse, error) {
	out, err := s.S.Repo.ListCustomer(ctx, r)
	return out, s.S.Error(err)
}
func (s *CustomerService) Get(ctx context.Context, r *pb.GetCustomerRequest) (*pb.Customer, error) {
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.GetCustomer(ctx, r.Id)
	return out, s.S.Error(err)
}
func (s *CustomerService) Create(ctx context.Context, r *pb.CreateCustomerRequest) (*pb.Customer, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Data == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.CreateCustomer(ctx, id, r.Data)
	return out, s.S.Error(err)
}
func (s *CustomerService) Update(ctx context.Context, r *pb.UpdateCustomerRequest) (*pb.Customer, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.UpdateCustomer(ctx, id, r)
	return out, s.S.Error(err)
}
