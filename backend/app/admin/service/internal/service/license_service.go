package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/licenseclient"
	"context"
	"errors"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/types/known/emptypb"
)

type MasterLicenseService struct {
	admin.UnimplementedMasterLicenseServiceServer
	usecase *biz.LicenseUsecase
}

func NewMasterLicenseService(u *biz.LicenseUsecase) *MasterLicenseService {
	return &MasterLicenseService{usecase: u}
}
func (s *MasterLicenseService) Get(ctx context.Context, _ *emptypb.Empty) (*pb.MasterLicenseStatus, error) {
	return s.usecase.Repository.Status(ctx)
}
func (s *MasterLicenseService) Activate(ctx context.Context, req *pb.ActivateMasterLicenseRequest) (*pb.MasterLicenseStatus, error) {
	if req == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	result, err := s.usecase.Contact(ctx, req.ActivationCode, true)
	return result, licenseServiceError(err)
}
func (s *MasterLicenseService) Check(ctx context.Context, _ *emptypb.Empty) (*pb.MasterLicenseStatus, error) {
	result, err := s.usecase.Contact(ctx, "", false)
	return result, licenseServiceError(err)
}

type UserLicenseModeService struct {
	user.UnimplementedLicenseModeServiceServer
	repo biz.LicenseRepository
}

func NewUserLicenseModeService(repo biz.LicenseRepository) *UserLicenseModeService {
	return &UserLicenseModeService{repo: repo}
}
func (s *UserLicenseModeService) Mode(ctx context.Context, _ *emptypb.Empty) (*pb.MasterLicenseMode, error) {
	result, err := s.repo.Status(ctx)
	if err != nil {
		return nil, err
	}
	mode := &pb.MasterLicenseMode{Mode: result.Runtime.Mode, Reason: result.Runtime.Reason, Writable: result.Runtime.Writable}
	if !mode.Writable {
		mode.Reason = "LICENSE_READ_ONLY"
	} else if mode.Mode == pb.LicenseRunMode_LICENSE_RUN_MODE_FULL_WARNING {
		mode.Reason = "LICENSE_WARNING"
	}
	return mode, nil
}
func licenseServiceError(err error) error {
	if err == nil {
		return nil
	}
	var failure *licenseclient.Failure
	if errors.As(err, &failure) {
		if failure.Offline {
			return kerrors.ServiceUnavailable(failure.Reason, "授权中心暂时不可达")
		}
		return kerrors.BadRequest(failure.Reason, "授权请求未通过")
	}
	return err
}
