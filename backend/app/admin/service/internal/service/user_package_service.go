package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type UserPackageService struct {
	LicenseWriteGate
	admin.UnimplementedUserPackageServiceServer
	Repo     *data.UserPackageRepo
	Deletion *data.PackageDeleteRepo
}

func (s *UserPackageService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListAdminUserPackagesResponse, error) {
	return s.Repo.List(ctx, q)
}

func (s *UserPackageService) Get(ctx context.Context, q *pb.GetUserPackageRequest) (*pb.AdminUserPackage, error) {
	return s.Repo.Get(ctx, q.GetId())
}

func (s *UserPackageService) Enable(ctx context.Context, q *pb.ChangeUserPackageStatusRequest) (*pb.AdminUserPackage, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.SetAdminDisabled(ctx, q, false, actor.UserId)
}

func (s *UserPackageService) Disable(ctx context.Context, q *pb.ChangeUserPackageStatusRequest) (*pb.AdminUserPackage, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.SetAdminDisabled(ctx, q, true, actor.UserId)
}

func (s *UserPackageService) Sync(ctx context.Context, q *pb.SyncUserPackageRequest) (*pb.AdminUserPackage, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Sync(ctx, q)
}

func (s *UserPackageService) AdjustUsage(ctx context.Context, q *pb.AdjustUserPackageUsageRequest) (*pb.AdminUserPackage, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.AdjustUsage(ctx, q, actor.UserId)
}

type MyUserPackageService struct {
	user.UnimplementedMyUserPackageServiceServer
	Repo         *data.UserPackageRepo
	Entitlements *data.PackageEntitlementsRepo
}

func (s *MyUserPackageService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListUserPackagesResponse, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListOwned(ctx, id, q)
}

func (s *MyUserPackageService) Get(ctx context.Context, q *pb.GetUserPackageRequest) (*pb.UserPackage, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.GetOwned(ctx, id, q.GetId())
}

func (s *MyUserPackageService) Rename(ctx context.Context, q *pb.RenameUserPackageRequest) (*pb.UserPackage, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.RenameOwned(ctx, id, q)
}

func (s *MyUserPackageService) GetPurchaseOptions(ctx context.Context, q *pb.GetUserPackageRequest) (*pb.UserPackagePurchaseOptions, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.PurchaseOptions(ctx, id, q.GetId())
}

func (s *MyUserPackageService) ListTrafficPackOffers(ctx context.Context, q *pb.ListUserPackagePacksRequest) (*pb.ListUserPackageTrafficPackOffersResponse, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Entitlements.ListTrafficPackOffers(ctx, id, q)
}

func (s *MyUserPackageService) ListUpgradePackOffers(ctx context.Context, q *pb.ListUserPackagePacksRequest) (*pb.ListUserPackageUpgradePackOffersResponse, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Entitlements.ListUpgradePackOffers(ctx, id, q)
}

func (s *MyUserPackageService) ListOwnedTrafficPacks(ctx context.Context, q *pb.ListUserPackagePacksRequest) (*pb.ListOwnedTrafficPacksResponse, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Entitlements.ListPackageOwnedTrafficPacks(ctx, id, q)
}

func (s *MyUserPackageService) ListOwnedUpgradePacks(ctx context.Context, q *pb.ListUserPackagePacksRequest) (*pb.ListOwnedUpgradePacksResponse, error) {
	id, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Entitlements.ListPackageOwnedUpgradePacks(ctx, id, q)
}
