package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type MenuService struct{ S *SellerServices }

func (s *MenuService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListMenuResponse, error) {
	out, err := s.S.Repo.ListMenu(ctx, r)
	return out, s.S.Error(err)
}
