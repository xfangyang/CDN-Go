package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type PackageGroupService struct {
	LicenseWriteGate
	admin.UnimplementedPackageGroupServiceServer
	Repo *data.PackageRepo
}

func (s *PackageGroupService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListPackageGroupsResponse, error) {
	return s.Repo.ListGroups(ctx, q)
}

func (s *PackageGroupService) Get(ctx context.Context, q *pb.GetPackageGroupRequest) (*pb.PackageGroup, error) {
	return s.Repo.GetGroup(ctx, q.GetId())
}

func (s *PackageGroupService) Create(ctx context.Context, q *pb.CreatePackageGroupRequest) (*pb.PackageGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreateGroup(ctx, q)
}

func (s *PackageGroupService) Update(ctx context.Context, q *pb.UpdatePackageGroupRequest) (*pb.PackageGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateGroup(ctx, q)
}

func (s *PackageGroupService) Delete(ctx context.Context, q *pb.DeletePackageGroupRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.Repo.DeleteGroup(ctx, q); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

type PackagePlanService struct {
	LicenseWriteGate
	admin.UnimplementedPackagePlanServiceServer
	Repo *data.PackageRepo
}

func (s *PackagePlanService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListPackagePlansResponse, error) {
	return s.Repo.ListPlans(ctx, q)
}

func (s *PackagePlanService) Get(ctx context.Context, q *pb.GetPackagePlanRequest) (*pb.PackagePlan, error) {
	return s.Repo.GetPlan(ctx, q.GetId())
}

func (s *PackagePlanService) Create(ctx context.Context, q *pb.CreatePackagePlanRequest) (*pb.PackagePlan, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreatePlan(ctx, q)
}

func (s *PackagePlanService) Update(ctx context.Context, q *pb.UpdatePackagePlanRequest) (*pb.PackagePlan, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdatePlan(ctx, q)
}

func (s *PackagePlanService) Enable(ctx context.Context, q *pb.ChangePackagePlanStatusRequest) (*pb.PackagePlan, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetPlanEnabled(ctx, q, true)
}

func (s *PackagePlanService) Disable(ctx context.Context, q *pb.ChangePackagePlanStatusRequest) (*pb.PackagePlan, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetPlanEnabled(ctx, q, false)
}

func (s *PackagePlanService) ListAssignments(ctx context.Context, q *paging.PagingRequest) (*pb.ListPackagePlanAssignmentsResponse, error) {
	return s.Repo.ListAssignments(ctx, q)
}

func (s *PackagePlanService) GrantAssignment(ctx context.Context, q *pb.ChangePackagePlanAssignmentRequest) (*pb.PackagePlan, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetAssignment(ctx, q, true)
}

func (s *PackagePlanService) RevokeAssignment(ctx context.Context, q *pb.ChangePackagePlanAssignmentRequest) (*pb.PackagePlan, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetAssignment(ctx, q, false)
}

type PackageCatalogService struct {
	user.UnimplementedPackageCatalogServiceServer
	Repo *data.PackageRepo
}

func (s *PackageCatalogService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListPackageOffersResponse, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListOffers(ctx, uid, q)
}

func (s *PackageCatalogService) Get(ctx context.Context, q *pb.GetPackagePlanRequest) (*pb.PackageOffer, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.GetOffer(ctx, uid, q.GetId())
}
