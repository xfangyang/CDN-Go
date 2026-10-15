package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type PermissionService struct{ S *SellerServices }

func (s *PermissionService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListPermissionResponse, error) {
	out, err := s.S.Repo.ListPermission(ctx, r)
	return out, s.S.Error(err)
}
func (s *PermissionService) ListRoles(ctx context.Context, r *paging.PagingRequest) (*pb.ListRoleResponse, error) {
	out, err := s.S.Repo.ListRole(ctx, r)
	if err != nil {
		return nil, s.S.Error(err)
	}
	if err = s.S.Repo.RolePermissions(ctx, out.Items); err != nil {
		return nil, s.S.Error(err)
	}
	return out, nil
}
func (s *PermissionService) ListAccounts(ctx context.Context, r *paging.PagingRequest) (*pb.ListSellerAccountResponse, error) {
	out, err := s.S.Repo.ListAccounts(ctx, r)
	return out, s.S.Error(err)
}
func (s *PermissionService) CreateRole(ctx context.Context, r *pb.CreateRoleRequest) (*pb.Role, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.SaveRole(ctx, id, 0, 0, r.Data)
	if err != nil {
		return nil, s.S.Error(err)
	}
	if err = s.S.Authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}
	return out, nil
}
func (s *PermissionService) UpdateRole(ctx context.Context, r *pb.UpdateRoleRequest) (*pb.Role, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.SaveRole(ctx, id, r.Id, r.Revision, r.Data)
	if err != nil {
		return nil, s.S.Error(err)
	}
	if err = s.S.Authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}
	return out, nil
}
func (s *PermissionService) CreateAccount(ctx context.Context, r *pb.CreateSellerAccountRequest) (*pb.SellerAccount, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.SaveAccount(ctx, id, 0, 0, r.Data, r.InitialPassword)
	return out, s.S.Error(err)
}
func (s *PermissionService) UpdateAccount(ctx context.Context, r *pb.UpdateSellerAccountRequest) (*pb.SellerAccount, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.SaveAccount(ctx, id, r.Id, r.Revision, r.Data, "")
	return out, s.S.Error(err)
}
func (s *PermissionService) SyncApis(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	if err := s.S.SyncAPIs(ctx); err != nil {
		return nil, s.S.Error(err)
	}
	if err := s.S.Authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *PermissionService) SyncMenus(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	if err := s.S.Repo.SyncMenus(ctx); err != nil {
		return nil, s.S.Error(err)
	}
	return &emptypb.Empty{}, nil
}
