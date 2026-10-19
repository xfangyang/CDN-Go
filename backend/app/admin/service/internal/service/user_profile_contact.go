package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

func (s *UserProfileService) SetEmailRepository(repo *data.CustomerRepo) { s.registration = repo }
func (s *UserProfileService) BindContact(ctx context.Context, req *identityV1.BindContactRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	op, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if s.registration == nil {
		return nil, authenticationV1.ErrorInternalServerError("email verification is unavailable")
	}
	if req.GetEmail() == nil {
		return nil, authenticationV1.ErrorBadRequest("only email binding is supported")
	}
	if err = s.registration.IssueEmail(ctx, appjwt.AudienceAdmin, "BIND_EMAIL", req.GetEmail().GetEmail(), op.UserId); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *UserProfileService) VerifyContact(ctx context.Context, req *identityV1.VerifyContactRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	noStore(ctx)
	op, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if s.registration == nil {
		return nil, authenticationV1.ErrorInternalServerError("email verification is unavailable")
	}
	if req.GetEmail() == nil {
		return nil, authenticationV1.ErrorBadRequest("only email verification is supported")
	}
	if err = s.registration.BindEmail(ctx, appjwt.AudienceAdmin, op.UserId, req.GetEmail().GetEmail(), req.GetEmail().GetCode(), ""); err != nil {
		return nil, err
	}
	clearRefreshCookies(ctx)
	return &emptypb.Empty{}, nil
}
