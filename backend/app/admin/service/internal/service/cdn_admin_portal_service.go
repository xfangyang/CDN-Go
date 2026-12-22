package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	identity "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"google.golang.org/protobuf/types/known/emptypb"
)

type portalIdentity struct {
	users data.UserRepo
	roles *data.RoleRepo
}

func (s portalIdentity) access(ctx context.Context, audience string) (biz.PortalAccess, error) {
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return biz.PortalAccess{}, err
	}
	user, err := s.users.Get(ctx, &identity.GetUserRequest{QueryBy: &identity.GetUserRequest_Id{Id: actor.GetUserId()}})
	if err != nil {
		return biz.PortalAccess{}, err
	}
	if err = biz.CheckMasterIdentity(user, audience); err != nil {
		return biz.PortalAccess{}, err
	}
	codes, err := s.roles.EffectivePermissionCodes(ctx, user.GetRoleIds())
	if err != nil {
		return biz.PortalAccess{}, err
	}
	return biz.PortalAccess{Account: &pb.MasterAccount{Id: user.GetId(), Username: user.GetUsername(), Nickname: user.GetNickname(), UserType: user.GetUserType(), Roles: actor.GetRoles()}, Codes: codes}, nil
}

type CdnAdminPortalService struct {
	admin.UnimplementedCdnAdminPortalServiceServer
	identity portalIdentity
	usecase  biz.PortalUsecase
	// Overview reads the service overview's figures. / M8-06
	Overview   biz.OverviewUsecase
	Statistics biz.StatisticsUsecase
	SiteLogs   biz.LogUsecase
}

func NewCdnAdminPortalService(users data.UserRepo, roles *data.RoleRepo, repo biz.PortalRepository) *CdnAdminPortalService {
	return &CdnAdminPortalService{identity: portalIdentity{users: users, roles: roles}, usecase: biz.PortalUsecase{Repository: repo}}
}
func (s *CdnAdminPortalService) GetOverview(ctx context.Context, _ *emptypb.Empty) (*pb.AdminPortalOverview, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceAdmin)
	if err != nil {
		return nil, err
	}
	return s.usecase.Admin(ctx, access)
}
