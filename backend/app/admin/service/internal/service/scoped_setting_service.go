package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"
	"context"
)

type ScopedSettingService struct {
	LicenseWriteGate
	admin.UnimplementedScopedSettingServiceServer
	Repository *data.NodeRepo
}

func (s *ScopedSettingService) Get(ctx context.Context, req *pb.GetScopedSettingRequest) (*pb.ScopedSetting, error) {
	return s.Repository.GetScoped(ctx, req)
}
func (s *ScopedSettingService) Update(ctx context.Context, req *pb.UpdateScopedSettingRequest) (*pb.ScopedSetting, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	op, e := auth.FromContext(ctx)
	if e != nil {
		return nil, e
	}
	return s.Repository.UpdateScoped(ctx, req, op.UserId)
}
