package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/data"
)

type PackagePurchaseService struct {
	admin.UnimplementedPackagePurchaseServiceServer
	Repo *data.PackagePurchaseRepo
}

func (s *PackagePurchaseService) Assign(ctx context.Context, q *pb.AdminAssignPackageRequest) (*pb.AdminPackagePurchaseResult, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Assign(ctx, actor, q)
}

func (s *PackagePurchaseService) Extend(ctx context.Context, q *pb.AdminExtendPackageRequest) (*pb.AdminPackagePurchaseResult, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Extend(ctx, actor, q)
}

type MyPackagePurchaseService struct {
	user.UnimplementedMyPackagePurchaseServiceServer
	Repo *data.PackagePurchaseRepo
}

func (s *MyPackagePurchaseService) Quote(ctx context.Context, q *pb.PackagePurchaseSelection) (*pb.PackagePurchaseQuote, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Quote(ctx, actor, q)
}

func (s *MyPackagePurchaseService) Checkout(ctx context.Context, q *pb.ConfirmPackagePurchaseRequest) (*pb.PackagePurchaseResult, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Checkout(ctx, actor, q)
}
