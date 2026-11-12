package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/data"

	"google.golang.org/protobuf/types/known/emptypb"
)

type PackageUsageReader interface {
	AdminMonitor(context.Context, uint64) (*pb.AdminPackageMonitor, error)
	AdminHistory(context.Context, *pb.GetPackageUsageHistoryRequest) (*pb.PackageUsageHistory, error)
	UserMonitor(context.Context, uint64, uint32) (*pb.PackageMonitor, error)
	UserHistory(context.Context, *pb.GetPackageUsageHistoryRequest, uint32) (*pb.PackageUsageHistory, error)
}

type PackageUsageService struct {
	admin.UnimplementedPackageUsageServiceServer
	Repo   PackageUsageReader
	System *data.SystemRepo
}

func (s *PackageUsageService) GetMonitor(ctx context.Context, req *pb.GetPackageMonitorRequest) (*pb.AdminPackageMonitor, error) {
	return s.Repo.AdminMonitor(ctx, req.GetId())
}

func (s *PackageUsageService) GetHistory(ctx context.Context, req *pb.GetPackageUsageHistoryRequest) (*pb.PackageUsageHistory, error) {
	return s.Repo.AdminHistory(ctx, req)
}

func (s *PackageUsageService) GetTimeZone(ctx context.Context, _ *emptypb.Empty) (*pb.PackageUsageTimeZone, error) {
	zone, err := s.System.SiteDisplayTimeZone(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.PackageUsageTimeZone{TimeZone: zone}, nil
}

type MyPackageUsageService struct {
	user.UnimplementedMyPackageUsageServiceServer
	Repo PackageUsageReader
}

func (s *MyPackageUsageService) GetMonitor(ctx context.Context, req *pb.GetPackageMonitorRequest) (*pb.PackageMonitor, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.UserMonitor(ctx, req.GetId(), owner)
}

func (s *MyPackageUsageService) GetHistory(ctx context.Context, req *pb.GetPackageUsageHistoryRequest) (*pb.PackageUsageHistory, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.UserHistory(ctx, req, owner)
}
