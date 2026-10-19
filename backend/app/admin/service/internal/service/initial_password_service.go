package service

import (
	cdnAdmin "cdn-go/api/gen/go/cdn/admin/service/v1"
	cdnV1 "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/routepolicy"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type InitialPasswordService struct {
	cdnAdmin.UnimplementedAccountSecurityServiceServer
	security      *biz.AccountSecurityUsecase
	authenticator *data.Authenticator
}

func NewInitialPasswordService(security *biz.AccountSecurityUsecase, authenticator *data.Authenticator) *InitialPasswordService {
	return &InitialPasswordService{security: security, authenticator: authenticator}
}
func (s *InitialPasswordService) CompleteInitialPassword(ctx context.Context, request *cdnV1.CompleteInitialPasswordRequest) (*emptypb.Empty, error) {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	noStore(ctx)
	if err := s.security.Complete(ctx, request.GetTicket(), request.GetNewPassword()); err != nil {
		return nil, err
	}
	clearRefreshCookies(ctx)
	return &emptypb.Empty{}, nil
}
