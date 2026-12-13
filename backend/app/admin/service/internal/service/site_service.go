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

// SiteService is the admin portal's website management. / 管理端网站。
type SiteService struct {
	LicenseWriteGate
	admin.UnimplementedSiteServiceServer
	Repo *data.SiteRepo
}

func (s *SiteService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListSitesResponse, error) {
	return s.Repo.List(ctx, 0, q)
}
func (s *SiteService) Get(ctx context.Context, q *pb.GetSiteRequest) (*pb.Site, error) {
	return s.Repo.Get(ctx, 0, q.GetId())
}
func (s *SiteService) Create(ctx context.Context, q *pb.CreateSiteRequest) (*pb.Site, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Create(ctx, 0, q.GetData())
}
func (s *SiteService) Update(ctx context.Context, q *pb.UpdateSiteRequest) (*pb.Site, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, 0, q)
}
func (s *SiteService) Enable(ctx context.Context, q *pb.ChangeSiteStatusRequest) (*pb.Site, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetEnabled(ctx, 0, q.GetId(), q.GetRevision(), true)
}
func (s *SiteService) Disable(ctx context.Context, q *pb.ChangeSiteStatusRequest) (*pb.Site, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetEnabled(ctx, 0, q.GetId(), q.GetRevision(), false)
}
func (s *SiteService) Delete(ctx context.Context, q *pb.DeleteSiteRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, 0, q.GetId(), q.GetRevision())
}

// MySiteService is the user portal; every call is scoped to the caller. / 用户端网站。
type MySiteService struct {
	LicenseWriteGate
	user.UnimplementedMySiteServiceServer
	Repo *data.SiteRepo
}

func (s *MySiteService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListSitesResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, owner, q)
}
func (s *MySiteService) Get(ctx context.Context, q *pb.GetSiteRequest) (*pb.Site, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Get(ctx, owner, q.GetId())
}
func (s *MySiteService) writer(ctx context.Context) (uint32, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return 0, err
	}
	return owner, biz.GuardBusiness(ctx, s.License)
}
func (s *MySiteService) Create(ctx context.Context, q *pb.CreateSiteRequest) (*pb.Site, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	if q.GetData() != nil && q.GetData().UserId != nil && q.GetData().GetUserId() != uint64(owner) {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	return s.Repo.Create(ctx, owner, q.GetData())
}
func (s *MySiteService) Update(ctx context.Context, q *pb.UpdateSiteRequest) (*pb.Site, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, owner, q)
}
func (s *MySiteService) Enable(ctx context.Context, q *pb.ChangeSiteStatusRequest) (*pb.Site, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.SetEnabled(ctx, owner, q.GetId(), q.GetRevision(), true)
}
func (s *MySiteService) Disable(ctx context.Context, q *pb.ChangeSiteStatusRequest) (*pb.Site, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.SetEnabled(ctx, owner, q.GetId(), q.GetRevision(), false)
}
func (s *MySiteService) Delete(ctx context.Context, q *pb.DeleteSiteRequest) (*emptypb.Empty, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, owner, q.GetId(), q.GetRevision())
}
