package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
	"slices"
)

type CDNSettingService struct {
	LicenseWriteGate
	admin.UnimplementedSettingServiceServer
	repo *data.CustomerRepo
}

func (s *CDNSettingService) GetSection(ctx context.Context, req *pb.GetSystemSettingRequest) (*pb.SystemSetting, error) {
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	return data.NewSystemRepo(s.repo).GetSection(ctx, req.GetSection())
}
func (s *CDNSettingService) UpdateSection(ctx context.Context, req *pb.UpdateSystemSettingRequest) (*pb.SystemSetting, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	return data.NewSystemRepo(s.repo).UpdateSection(ctx, req)
}

func NewCDNSettingService(repo *data.CustomerRepo) *CDNSettingService {
	return &CDNSettingService{repo: repo}
}
func requireMasterSuperAdmin(ctx context.Context) error {
	op, err := auth.FromContext(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(op.GetRoles(), "super_admin") {
		return biz.CustomerError("FORBIDDEN")
	}
	return nil
}
func (s *CDNSettingService) GetRegistration(ctx context.Context, _ *emptypb.Empty) (*pb.RegistrationSetting, error) {
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetRegistration(ctx)
}
func (s *CDNSettingService) UpdateRegistration(ctx context.Context, req *pb.UpdateRegistrationSettingRequest) (*pb.RegistrationSetting, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	return s.repo.UpdateRegistration(ctx, req)
}
func (s *CDNSettingService) GetMail(ctx context.Context, _ *emptypb.Empty) (*pb.MailSetting, error) {
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetMail(ctx)
}
func (s *CDNSettingService) UpdateMail(ctx context.Context, req *pb.UpdateMailSettingRequest) (*pb.MailSetting, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	return s.repo.UpdateMail(ctx, req)
}
func (s *CDNSettingService) TestMail(ctx context.Context, req *pb.EmailTestRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := requireMasterSuperAdmin(ctx); err != nil {
		return nil, err
	}
	if err := s.repo.TestMail(ctx, req.GetEmail()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
