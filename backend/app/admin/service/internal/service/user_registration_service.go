package service

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type UserRegistrationService struct {
	LicenseWriteGate
	user.UnimplementedRegistrationServiceServer
	repo *data.CustomerRepo
}

func NewUserRegistrationService(repo *data.CustomerRepo) *UserRegistrationService {
	return &UserRegistrationService{repo: repo}
}
func (s *UserRegistrationService) Configuration(ctx context.Context, _ *emptypb.Empty) (*pb.RegistrationConfiguration, error) {
	cfg, err := s.repo.GetRegistration(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.RegistrationConfiguration{Enabled: cfg.Enabled, EmailVerificationRequired: true}, nil
}
func (s *UserRegistrationService) SendRegistrationCode(ctx context.Context, req *pb.EmailCodeRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.repo.IssueEmail(ctx, appjwt.AudienceUser, "REGISTER", req.GetEmail(), 0); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *UserRegistrationService) Register(ctx context.Context, req *pb.RegisterCustomerRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.repo.RegisterCustomer(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *UserRegistrationService) ForgotPassword(ctx context.Context, req *pb.EmailCodeRequest) (*emptypb.Empty, error) {
	if err := s.repo.IssueEmail(ctx, appjwt.AudienceUser, "RESET_PASSWORD", req.GetEmail(), 0); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *UserRegistrationService) ResetPassword(ctx context.Context, req *pb.ResetCustomerPasswordRequest) (*emptypb.Empty, error) {
	if err := s.repo.ResetEmailPassword(ctx, appjwt.AudienceUser, req.GetEmail(), req.GetCode(), req.GetNewPassword()); err != nil {
		return nil, err
	}
	clearRefreshCookies(customerContext(ctx))
	return &emptypb.Empty{}, nil
}
func customerOperator(ctx context.Context) (uint32, error) {
	op, err := auth.FromContext(ctx)
	if err != nil {
		return 0, err
	}
	if op.Audience != appjwt.AudienceUser || op.UserType != appjwt.UserTypeCustomer || op.UserId == 0 {
		return 0, biz.CustomerError("FORBIDDEN")
	}
	return op.UserId, nil
}
func (s *UserRegistrationService) Profile(ctx context.Context, _ *emptypb.Empty) (*pb.CustomerProfile, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.Profile(ctx, uid)
}
func (s *UserRegistrationService) SendBindingCode(ctx context.Context, req *pb.EmailCodeRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.repo.IssueEmail(ctx, appjwt.AudienceUser, "BIND_EMAIL", req.GetEmail(), uid); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *UserRegistrationService) BindEmail(ctx context.Context, req *pb.BindCustomerEmailRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.repo.BindEmail(ctx, appjwt.AudienceUser, uid, req.GetEmail(), req.GetCode(), req.GetCurrentPassword()); err != nil {
		return nil, err
	}
	clearRefreshCookies(customerContext(ctx))
	return &emptypb.Empty{}, nil
}
