package service

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type UserSubscriptionService struct {
	user.UnimplementedNotificationSubscriptionServiceServer
	repo *data.SystemRepo
}

func NewUserSubscriptionService(repo *data.SystemRepo) *UserSubscriptionService {
	return &UserSubscriptionService{repo: repo}
}
func (s *UserSubscriptionService) List(ctx context.Context, _ *emptypb.Empty) (*pb.ListNotificationSubscriptionsResponse, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListSubscriptions(ctx, uint64(uid))
}
func (s *UserSubscriptionService) Update(ctx context.Context, req *pb.UpdateNotificationSubscriptionRequest) (*pb.CdnNotificationSubscription, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.UpdateSubscription(ctx, uint64(uid), req)
}
