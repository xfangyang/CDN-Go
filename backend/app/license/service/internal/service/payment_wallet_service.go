package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type PaymentWalletService struct{ S *StoreServices }

func (s *PaymentWalletService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListPaymentWalletResponse, error) {
	out, err := s.S.Repo.ListPaymentWallet(ctx, r)
	return out, s.S.Error(err)
}
func (s *PaymentWalletService) Create(ctx context.Context, r *pb.CreatePaymentWalletRequest) (*pb.PaymentWallet, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.SavePaymentWallet(ctx, id, r, nil)
	return out, s.S.Error(err)
}
func (s *PaymentWalletService) Update(ctx context.Context, r *pb.UpdatePaymentWalletRequest) (*pb.PaymentWallet, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.SavePaymentWallet(ctx, id, nil, r)
	return out, s.S.Error(err)
}
