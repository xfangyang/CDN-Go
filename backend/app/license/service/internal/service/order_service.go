package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/middleware/idempotency"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type OrderService struct{ S *StoreServices }

func (s *OrderService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListOrderResponse, error) {
	out, err := s.S.Repo.ListOrder(ctx, r, 0)
	return out, s.S.Error(err)
}
func (s *OrderService) Get(ctx context.Context, r *pb.GetOrderRequest) (*pb.Order, error) {
	if r == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.GetOrder(ctx, r.Id, 0)
	return out, s.S.Error(err)
}
func (s *OrderService) Review(ctx context.Context, r *pb.ReviewOrderRequest) (*pb.Order, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Orders.Review(ctx, id, idempotency.Key(ctx), r)
	return out, s.S.Error(err)
}
