package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	cdnV1 "cdn-go/api/gen/go/cdn/service/v1"
	cdnUser "cdn-go/api/gen/go/cdn/user/service/v1"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

// UserAuthService shares verified credential machinery, never the admin HTTP interface. / 用户独立认证入口。
type UserAuthService struct {
	cdnUser.UnimplementedUserAuthServiceServer
	login   *AuthenticationService
	mfa     *MfaService
	initial *InitialPasswordService
}

func NewUserAuthService(login *AuthenticationService, mfa *MfaService, initial *InitialPasswordService) *UserAuthService {
	return &UserAuthService{login: login, mfa: mfa, initial: initial}
}
func customerContext(ctx context.Context) context.Context {
	return appjwt.WithAudience(ctx, appjwt.AudienceUser)
}
func (s *UserAuthService) Login(ctx context.Context, req *authenticationV1.LoginRequest) (*authenticationV1.LoginResponse, error) {
	return s.login.Login(customerContext(ctx), req)
}
func (s *UserAuthService) RefreshToken(ctx context.Context, req *authenticationV1.LoginRequest) (*authenticationV1.LoginResponse, error) {
	return s.login.RefreshToken(customerContext(ctx), req)
}
func (s *UserAuthService) Logout(ctx context.Context, req *emptypb.Empty) (*emptypb.Empty, error) {
	return s.login.Logout(customerContext(ctx), req)
}
func (s *UserAuthService) Captcha(ctx context.Context, req *emptypb.Empty) (*authenticationV1.GenerateCaptchaResponse, error) {
	return s.login.GenerateCaptcha(customerContext(ctx), req)
}
func (s *UserAuthService) VerifyMfa(ctx context.Context, req *authenticationV1.VerifyMFAChallengeRequest) (*authenticationV1.LoginResponse, error) {
	return s.mfa.VerifyMFAChallenge(customerContext(ctx), req)
}
func (s *UserAuthService) CompleteInitialPassword(ctx context.Context, req *cdnV1.CompleteInitialPasswordRequest) (*emptypb.Empty, error) {
	return s.initial.CompleteInitialPassword(customerContext(ctx), req)
}
