package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type StoreCatalogService struct{ S *StoreServices }

func (s *StoreCatalogService) Site(ctx context.Context, _ *emptypb.Empty) (*pb.StoreSetting, error) {
	v, err := s.S.Repo.StoreSettings(ctx)
	if err != nil {
		return nil, s.S.Error(err)
	}
	return &pb.StoreSetting{Title: v.Title, Description: v.Description, InstallationGuide: v.InstallationGuide}, nil
}
func (s *StoreCatalogService) Packages(ctx context.Context, _ *emptypb.Empty) (*pb.ListStorePackageResponse, error) {
	out, err := s.S.Repo.CatalogPackages(ctx)
	return out, s.S.Error(err)
}
func (s *StoreCatalogService) Wallets(ctx context.Context, _ *emptypb.Empty) (*pb.ListPaymentWalletResponse, error) {
	out, err := s.S.Repo.CatalogWallets(ctx)
	return out, s.S.Error(err)
}
