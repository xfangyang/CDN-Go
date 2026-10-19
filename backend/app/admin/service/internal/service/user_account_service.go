package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	cdnV1 "cdn-go/api/gen/go/cdn/service/v1"
	cdnUser "cdn-go/api/gen/go/cdn/user/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type UserAccountService struct {
	cdnUser.UnimplementedUserAccountServiceServer
	users         data.UserRepo
	credentials   *data.UserCredentialRepo
	authenticator *data.Authenticator
	mfa           *MfaService
}

func NewUserAccountService(users data.UserRepo, credentials *data.UserCredentialRepo, authenticator *data.Authenticator, mfa *MfaService) *UserAccountService {
	return &UserAccountService{users: users, credentials: credentials, authenticator: authenticator, mfa: mfa}
}
func (s *UserAccountService) Me(ctx context.Context, _ *emptypb.Empty) (*cdnV1.MasterAccount, error) {
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	user, err := s.users.Get(ctx, &identityV1.GetUserRequest{QueryBy: &identityV1.GetUserRequest_Id{Id: actor.GetUserId()}})
	if err != nil {
		return nil, err
	}
	if err := biz.CheckMasterIdentity(user, appjwt.AudienceUser); err != nil {
		return nil, err
	}
	return &cdnV1.MasterAccount{Id: user.GetId(), Username: user.GetUsername(), Nickname: user.GetNickname(), UserType: user.GetUserType(), Roles: actor.GetRoles()}, nil
}
func (s *UserAccountService) ChangePassword(ctx context.Context, req *identityV1.ChangePasswordRequest) (*emptypb.Empty, error) {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.credentials.ChangeCredentialForUser(ctx, actor.GetUserId(), &authenticationV1.ChangeCredentialRequest{IdentityType: authenticationV1.UserCredential_USERNAME, Identifier: actor.GetUsername(), OldCredential: req.GetOldPassword(), NewCredential: req.GetNewPassword(), NeedDecrypt: true}); err != nil {
		return nil, err
	}
	if err := s.authenticator.RevokeUserTokenAllClientTypes(ctx, actor.GetUserId()); err != nil {
		return nil, err
	}
	clearRefreshCookies(customerContext(ctx))
	noStore(ctx)
	return &emptypb.Empty{}, nil
}
func (s *UserAccountService) MfaStatus(ctx context.Context, _ *authenticationV1.GetMFAStatusRequest) (*authenticationV1.GetMFAStatusResponse, error) {
	return s.mfa.GetMFAStatus(customerContext(ctx), &authenticationV1.GetMFAStatusRequest{})
}
func (s *UserAccountService) StartEnroll(ctx context.Context, req *authenticationV1.StartEnrollMethodRequest) (*authenticationV1.StartEnrollMethodResponse, error) {
	noStore(ctx)
	return s.mfa.StartEnrollMethod(customerContext(ctx), req)
}
func (s *UserAccountService) ConfirmEnroll(ctx context.Context, req *authenticationV1.ConfirmEnrollMethodRequest) (*authenticationV1.ConfirmEnrollMethodResponse, error) {
	return s.mfa.ConfirmEnrollMethod(customerContext(ctx), req)
}
func (s *UserAccountService) DisableMfa(ctx context.Context, req *authenticationV1.DisableMFARequest) (*emptypb.Empty, error) {
	return s.mfa.DisableMFA(customerContext(ctx), req)
}
