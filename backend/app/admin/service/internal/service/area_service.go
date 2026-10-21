package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type AreaService struct {
	LicenseWriteGate
	admin.UnimplementedAreaServiceServer
	repo *data.AreaRepo
}

func NewAreaService(repo *data.AreaRepo) *AreaService { return &AreaService{repo: repo} }
func (s *AreaService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListAreasResponse, error) {
	return s.repo.List(ctx, req)
}
func (s *AreaService) Get(ctx context.Context, req *pb.GetAreaRequest) (*pb.Area, error) {
	return s.repo.Get(ctx, req.GetId())
}
func (s *AreaService) Create(ctx context.Context, req *pb.CreateAreaRequest) (*pb.Area, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, req)
}
func (s *AreaService) Update(ctx context.Context, req *pb.UpdateAreaRequest) (*pb.Area, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, req)
}
func (s *AreaService) Delete(ctx context.Context, req *pb.GetAreaRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.repo.Delete(ctx, req.GetId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
