package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type StorePackageService struct{ S *StoreServices }

func (s *StorePackageService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListStorePackageResponse, error) {
	out, err := s.S.Repo.ListStorePackage(ctx, r)
	return out, s.S.Error(err)
}
func (s *StorePackageService) Create(ctx context.Context, r *pb.CreateStorePackageRequest) (*pb.StorePackage, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.SaveStorePackage(ctx, id, r, nil)
	return out, s.S.Error(err)
}
func (s *StorePackageService) Update(ctx context.Context, r *pb.UpdateStorePackageRequest) (*pb.StorePackage, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.SaveStorePackage(ctx, id, nil, r)
	return out, s.S.Error(err)
}
