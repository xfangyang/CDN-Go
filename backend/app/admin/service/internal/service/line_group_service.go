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

type LineGroupService struct {
	LicenseWriteGate
	admin.UnimplementedLineGroupServiceServer
	Repo *data.LineGroupRepo
}

func NewLineGroupService(repo *data.LineGroupRepo) *LineGroupService {
	return &LineGroupService{Repo: repo}
}
func (s *LineGroupService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListLineGroupsResponse, error) {
	return s.Repo.List(ctx, q)
}
func (s *LineGroupService) Get(ctx context.Context, q *pb.GetLineGroupRequest) (*pb.LineGroup, error) {
	return s.Repo.Get(ctx, q.GetId())
}
func (s *LineGroupService) Configuration(ctx context.Context, q *pb.GetLineGroupRequest) (*pb.LineConfiguration, error) {
	return s.Repo.Configuration(ctx, q.GetId())
}
func (s *LineGroupService) Create(ctx context.Context, q *pb.CreateLineGroupRequest) (*pb.LineGroup, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.Create(ctx, q)
}
func (s *LineGroupService) Update(ctx context.Context, q *pb.UpdateLineGroupRequest) (*pb.LineGroup, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.Update(ctx, q)
}
func (s *LineGroupService) SaveMembers(ctx context.Context, q *pb.SaveLineMembersRequest) (*pb.LineConfiguration, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.SaveMembers(ctx, q)
}
func (s *LineGroupService) Delete(ctx context.Context, q *pb.DeleteLineGroupRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.Delete(ctx, q.GetId(), q.GetRevision()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}
