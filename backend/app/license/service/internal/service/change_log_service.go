package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type ChangeLogService struct{ S *SellerServices }

func (s *ChangeLogService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListChangeLogResponse, error) {
	out, err := s.S.Repo.ListChangeLog(ctx, r)
	return out, s.S.Error(err)
}
