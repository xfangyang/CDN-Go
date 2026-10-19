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

type UserGroupService struct {
	LicenseWriteGate
	admin.UnimplementedUserGroupServiceServer
	repo *data.CustomerRepo
}

func NewUserGroupService(repo *data.CustomerRepo) *UserGroupService {
	return &UserGroupService{repo: repo}
}
func (s *UserGroupService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListUserGroupsResponse, error) {
	return s.repo.ListGroups(ctx, req)
}
func (s *UserGroupService) Get(ctx context.Context, req *pb.GetUserGroupRequest) (*pb.UserGroup, error) {
	return s.repo.GetGroup(ctx, req.GetId())
}
func (s *UserGroupService) Create(ctx context.Context, req *pb.CreateUserGroupRequest) (*pb.UserGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.CreateGroup(ctx, req)
}
func (s *UserGroupService) Update(ctx context.Context, req *pb.UpdateUserGroupRequest) (*pb.UserGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.UpdateGroup(ctx, req)
}
func (s *UserGroupService) Delete(ctx context.Context, req *pb.GetUserGroupRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.repo.DeleteGroup(ctx, req.GetId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *UserGroupService) SetDefault(ctx context.Context, req *pb.SetDefaultUserGroupRequest) (*pb.UserGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.SetDefaultGroup(ctx, req)
}
