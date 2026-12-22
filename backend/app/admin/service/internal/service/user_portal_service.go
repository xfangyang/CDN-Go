package service

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type UserPortalService struct {
	user.UnimplementedUserPortalServiceServer
	identity portalIdentity
	usecase  biz.PortalUsecase
	// Overview reads the service overview's figures. / M8-06
	Overview   biz.OverviewUsecase
	Statistics biz.StatisticsUsecase
	SiteLogs   biz.LogUsecase
}

func NewUserPortalService(users data.UserRepo, roles *data.RoleRepo, repo biz.PortalRepository) *UserPortalService {
	return &UserPortalService{identity: portalIdentity{users: users, roles: roles}, usecase: biz.PortalUsecase{Repository: repo}}
}
func (s *UserPortalService) GetOverview(ctx context.Context, _ *emptypb.Empty) (*pb.UserPortalOverview, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceUser)
	if err != nil {
		return nil, err
	}
	return s.usecase.User(ctx, access)
}
func (s *UserPortalService) GetNavigation(ctx context.Context, _ *emptypb.Empty) (*pb.UserPortalNavigation, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceUser)
	if err != nil {
		return nil, err
	}
	return biz.UserNavigation(access)
}
