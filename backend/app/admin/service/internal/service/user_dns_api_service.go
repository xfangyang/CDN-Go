package service

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

// MyDNSAPIService is the user portal's own DNS APIs; every call is scoped to
// the caller. / 用户端 DNS API（证书 DNS-01 验证）。
type MyDNSAPIService struct {
	LicenseWriteGate
	user.UnimplementedMyDNSAPIServiceServer
	Repo *data.UserDNSAPIRepo
}

func (s *MyDNSAPIService) writer(ctx context.Context) (uint64, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return 0, err
	}
	return uint64(owner), biz.GuardBusiness(ctx, s.License)
}

func (s *MyDNSAPIService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListUserDNSAPIsResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, uint64(owner), q)
}
func (s *MyDNSAPIService) Get(ctx context.Context, q *pb.GetUserDNSAPIRequest) (*pb.UserDNSAPI, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Get(ctx, uint64(owner), q.GetId())
}
func (s *MyDNSAPIService) Create(ctx context.Context, q *pb.CreateUserDNSAPIRequest) (*pb.UserDNSAPI, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Create(ctx, owner, q.GetData())
}
func (s *MyDNSAPIService) Update(ctx context.Context, q *pb.UpdateUserDNSAPIRequest) (*pb.UserDNSAPI, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, owner, q)
}

// ResolveSite adds the site's CNAME records with the caller's DNS APIs. / R-SITE-13
func (s *MyDNSAPIService) ResolveSite(ctx context.Context, q *pb.ResolveSiteDNSRequest) (*pb.ResolveSiteDNSResponse, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ResolveSite(ctx, owner, q.GetSiteId())
}
func (s *MyDNSAPIService) Delete(ctx context.Context, q *pb.DeleteUserDNSAPIRequest) (*emptypb.Empty, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, owner, q.GetId(), q.GetRevision())
}
