package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type CheckEventService struct{ S *SellerServices }

func (s *CheckEventService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListCheckEventResponse, error) {
	out, err := s.S.Repo.ListCheckEvent(ctx, r)
	return out, s.S.Error(err)
}
