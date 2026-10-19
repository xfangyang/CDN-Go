package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type CustomerService struct {
	LicenseWriteGate
	admin.UnimplementedCustomerServiceServer
	repo *data.CustomerRepo
}

func NewCustomerService(repo *data.CustomerRepo) *CustomerService {
	return &CustomerService{repo: repo}
}
func (s *CustomerService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListCustomersResponse, error) {
	return s.repo.ListCustomers(ctx, req)
}
func (s *CustomerService) Get(ctx context.Context, req *pb.GetCustomerRequest) (*pb.Customer, error) {
	return s.repo.GetCustomer(ctx, req.GetId())
}
func (s *CustomerService) Create(ctx context.Context, req *pb.CreateCustomerRequest) (*pb.Customer, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.CreateCustomer(ctx, req)
}
func (s *CustomerService) Update(ctx context.Context, req *pb.UpdateCustomerRequest) (*pb.Customer, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.UpdateCustomer(ctx, req)
}
