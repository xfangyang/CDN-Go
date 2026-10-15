package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type StoreSettingService struct{ S *StoreServices }

func (s *StoreSettingService) ListMail(ctx context.Context, r *paging.PagingRequest) (*pb.ListStoreMailResponse, error) {
	out, err := s.S.Repo.ListStoreMail(ctx, r)
	return out, s.S.Error(err)
}
func (s *StoreSettingService) Get(ctx context.Context, _ *emptypb.Empty) (*pb.StoreSetting, error) {
	out, err := s.S.Repo.StoreSettings(ctx)
	return out, s.S.Error(err)
}
func (s *StoreSettingService) Save(ctx context.Context, r *pb.StoreSetting) (*pb.StoreSetting, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.SaveStoreSettings(ctx, id, r)
	return out, s.S.Error(err)
}
func (s *StoreSettingService) TestMail(ctx context.Context, r *pb.TestStoreMailRequest) (*emptypb.Empty, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	if err = s.S.Repo.TestStoreMail(ctx, id, r.Email, s.S.Now().UTC()); err != nil {
		return nil, s.S.Error(err)
	}
	s.S.mailCommitted(ctx)
	return &emptypb.Empty{}, nil
}

type StoreAccountService struct{ S *StoreServices }

func (s *StoreAccountService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListStoreAccountResponse, error) {
	out, err := s.S.Repo.ListStoreAccount(ctx, r)
	return out, s.S.Error(err)
}
func (s *StoreAccountService) LinkCustomer(ctx context.Context, r *pb.LinkStoreCustomerRequest) (*pb.StoreAccount, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.LinkStoreCustomer(ctx, id, r)
	return out, s.S.Error(err)
}
