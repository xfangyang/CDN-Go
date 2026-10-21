package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"context"
)

type ConfigPublishService struct {
	LicenseWriteGate
	admin.UnimplementedConfigPublishServiceServer
	Repository biz.ConfigRepository
}

func (s *ConfigPublishService) Get(ctx context.Context, req *pb.GetConfigPublishRequest) (*pb.ConfigPublication, error) {
	if req == nil || !biz.ValidNodeID(req.NodeId) {
		return nil, biz.ConfigError("INVALID_REQUEST")
	}
	if s.Repository == nil {
		return nil, biz.ConfigError("NOT_READY")
	}
	return s.Repository.GetPublication(ctx, req.NodeId)
}
func (s *ConfigPublishService) Retry(ctx context.Context, req *pb.RetryConfigPublishRequest) (*pb.ConfigPublication, error) {
	if req == nil || !biz.ValidNodeID(req.NodeId) {
		return nil, biz.ConfigError("INVALID_REQUEST")
	}
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if s.Repository == nil {
		return nil, biz.ConfigError("NOT_READY")
	}
	if e := s.Repository.RetryPublication(ctx, req.NodeId); e != nil {
		return nil, e
	}
	return s.Repository.GetPublication(ctx, req.NodeId)
}
