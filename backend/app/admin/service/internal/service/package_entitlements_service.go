package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type UpgradePackService struct {
	LicenseWriteGate
	admin.UnimplementedUpgradePackServiceServer
	Repo *data.PackageEntitlementsRepo
}

func (s *UpgradePackService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListUpgradePacksResponse, error) {
	return s.Repo.ListUpgradePacks(ctx, q)
}

func (s *UpgradePackService) Get(ctx context.Context, q *pb.GetUpgradePackRequest) (*pb.UpgradePack, error) {
	return s.Repo.GetUpgradePack(ctx, q.GetId())
}

func (s *UpgradePackService) Create(ctx context.Context, q *pb.CreateUpgradePackRequest) (*pb.UpgradePack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreateUpgradePack(ctx, q)
}

func (s *UpgradePackService) Update(ctx context.Context, q *pb.UpdateUpgradePackRequest) (*pb.UpgradePack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateUpgradePack(ctx, q)
}

func (s *UpgradePackService) Enable(ctx context.Context, q *pb.ChangeUpgradePackStatusRequest) (*pb.UpgradePack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetUpgradePackEnabled(ctx, q, true)
}

func (s *UpgradePackService) Disable(ctx context.Context, q *pb.ChangeUpgradePackStatusRequest) (*pb.UpgradePack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetUpgradePackEnabled(ctx, q, false)
}

type TrafficPackService struct {
	LicenseWriteGate
	admin.UnimplementedTrafficPackServiceServer
	Repo *data.PackageEntitlementsRepo
}

func (s *TrafficPackService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListTrafficPacksResponse, error) {
	return s.Repo.ListTrafficPacks(ctx, q)
}

func (s *TrafficPackService) Get(ctx context.Context, q *pb.GetTrafficPackRequest) (*pb.TrafficPack, error) {
	return s.Repo.GetTrafficPack(ctx, q.GetId())
}

func (s *TrafficPackService) Create(ctx context.Context, q *pb.CreateTrafficPackRequest) (*pb.TrafficPack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreateTrafficPack(ctx, q)
}

func (s *TrafficPackService) Update(ctx context.Context, q *pb.UpdateTrafficPackRequest) (*pb.TrafficPack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateTrafficPack(ctx, q)
}

func (s *TrafficPackService) Enable(ctx context.Context, q *pb.ChangeTrafficPackStatusRequest) (*pb.TrafficPack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetTrafficPackEnabled(ctx, q, true)
}

func (s *TrafficPackService) Disable(ctx context.Context, q *pb.ChangeTrafficPackStatusRequest) (*pb.TrafficPack, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetTrafficPackEnabled(ctx, q, false)
}

func (s *UpgradePackService) ListSold(ctx context.Context, q *paging.PagingRequest) (*pb.ListUserUpgradePacksResponse, error) {
	return s.Repo.ListSoldUpgradePacks(ctx, q)
}

func (s *TrafficPackService) ListSold(ctx context.Context, q *paging.PagingRequest) (*pb.ListUserTrafficPacksResponse, error) {
	return s.Repo.ListSoldTrafficPacks(ctx, q)
}
