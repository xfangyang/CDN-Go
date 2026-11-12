package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type ReceivableService struct {
	admin.UnimplementedReceivableServiceServer
	Actions *data.ReceivableActions
}

func (s *ReceivableService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListReceivablesResponse, error) {
	return s.Actions.List(ctx, req)
}

func (s *ReceivableService) Create(ctx context.Context, req *pb.CreateReceivableRequest) (*pb.Receivable, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Actions.Create(ctx, req, actor)
}

func (s *ReceivableService) Settle(ctx context.Context, req *pb.SettleReceivableRequest) (*pb.Receivable, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Actions.Settle(ctx, req, actor)
}
