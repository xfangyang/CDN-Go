package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	"google.golang.org/protobuf/types/known/emptypb"
)

// aclPortal is shared by both portals: scope 0 is the admin portal (system
// ACLs), otherwise the calling customer. Writes pass the license gate. / §9.13
type aclPortal struct {
	LicenseWriteGate
	Repo     *data.AclRepo
	customer bool
}

func (s *aclPortal) scope(ctx context.Context, write bool) (uint32, error) {
	var owner uint32
	if s.customer {
		var err error
		if owner, err = customerOperator(ctx); err != nil {
			return 0, err
		}
	}
	if write {
		return owner, biz.GuardBusiness(ctx, s.License)
	}
	return owner, nil
}

func (s *aclPortal) List(ctx context.Context, q *pb.ListAclsRequest) (*pb.ListAclsResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, owner, q)
}
func (s *aclPortal) Create(ctx context.Context, q *pb.CreateAclRequest) (*pb.Acl, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.Create(ctx, owner, q.GetData())
}
func (s *aclPortal) Update(ctx context.Context, q *pb.UpdateAclRequest) (*pb.Acl, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, owner, q)
}
func (s *aclPortal) Delete(ctx context.Context, q *pb.DeleteAclRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, owner, q.GetId())
}

// AclService is the admin portal's ACL (system level). / 管理端 ACL。
type AclService struct{ aclPortal }

// MyAclService is the user portal; every call is scoped to the caller. / 用户端 ACL。
type MyAclService struct{ aclPortal }

var (
	_ admin.AclServiceHTTPServer  = (*AclService)(nil)
	_ user.MyAclServiceHTTPServer = (*MyAclService)(nil)
)

func NewAclService(repo *data.AclRepo) *AclService {
	return &AclService{aclPortal{Repo: repo}}
}

func NewMyAclService(repo *data.AclRepo) *MyAclService {
	return &MyAclService{aclPortal{Repo: repo, customer: true}}
}
