package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/routepolicy"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

func (s *AuthenticationService) SetEmailRepository(repo *data.CustomerRepo) { s.registration = repo }

// R-AUTH-01/04: legacy admin recovery uses the same durable engine, with its own portal. / 旧管理接口不跨身份找回。
func (s *AuthenticationService) ForgotPassword(ctx context.Context, req *authenticationV1.ForgotPasswordRequest) (*emptypb.Empty, error) {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	noStore(ctx)
	if s.registration == nil {
		return nil, authenticationV1.ErrorInternalServerError("email recovery is unavailable")
	}
	if err := s.registration.IssueEmail(ctx, appjwt.AudienceAdmin, "RESET_PASSWORD", req.GetIdentifier(), 0); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *AuthenticationService) ResetPasswordByCode(ctx context.Context, req *authenticationV1.ResetPasswordByCodeRequest) (*emptypb.Empty, error) {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	noStore(ctx)
	if s.registration == nil {
		return nil, authenticationV1.ErrorInternalServerError("email recovery is unavailable")
	}
	if err := s.registration.ResetEmailPassword(ctx, appjwt.AudienceAdmin, req.GetIdentifier(), req.GetCode(), req.GetNewPassword()); err != nil {
		return nil, err
	}
	clearRefreshCookies(ctx)
	return &emptypb.Empty{}, nil
}
