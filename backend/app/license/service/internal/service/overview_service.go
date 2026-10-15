package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type OverviewService struct{ S *SellerServices }

func (s *OverviewService) Get(ctx context.Context, _ *emptypb.Empty) (*pb.OverviewResponse, error) {
	out, err := s.S.Repo.Overview(ctx)
	return out, s.S.Error(err)
}
