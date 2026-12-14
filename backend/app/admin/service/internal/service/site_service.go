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

// 批量添加与分组. / §9.9, M6-02, M6-05
func (s *SiteService) BatchCreate(ctx context.Context, q *pb.BatchCreateSitesRequest) (*pb.BatchCreateSitesResponse, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.BatchCreate(ctx, 0, q)
}
func (s *SiteService) ListGroups(ctx context.Context, q *pb.ListSiteGroupsRequest) (*pb.ListSiteGroupsResponse, error) {
	return s.Repo.ListGroups(ctx, 0, q.GetUserId())
}
func (s *SiteService) CreateGroup(ctx context.Context, q *pb.CreateSiteGroupRequest) (*pb.SiteGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreateGroup(ctx, 0, q.GetData())
}
func (s *SiteService) UpdateGroup(ctx context.Context, q *pb.UpdateSiteGroupRequest) (*pb.SiteGroup, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateGroup(ctx, 0, q)
}
func (s *SiteService) DeleteGroup(ctx context.Context, q *pb.DeleteSiteGroupRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteGroup(ctx, 0, q.GetId())
}

func (s *MySiteService) BatchCreate(ctx context.Context, q *pb.BatchCreateSitesRequest) (*pb.BatchCreateSitesResponse, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.BatchCreate(ctx, owner, q)
}
func (s *MySiteService) ListGroups(ctx context.Context, _ *pb.ListSiteGroupsRequest) (*pb.ListSiteGroupsResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListGroups(ctx, owner, 0)
}
func (s *MySiteService) CreateGroup(ctx context.Context, q *pb.CreateSiteGroupRequest) (*pb.SiteGroup, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateGroup(ctx, owner, q.GetData())
}
func (s *MySiteService) UpdateGroup(ctx context.Context, q *pb.UpdateSiteGroupRequest) (*pb.SiteGroup, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateGroup(ctx, owner, q)
}
func (s *MySiteService) DeleteGroup(ctx context.Context, q *pb.DeleteSiteGroupRequest) (*emptypb.Empty, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteGroup(ctx, owner, q.GetId())
}

// 默认设置 / R-SITE-02: admins edit GLOBAL, AREA and any USER template;
// customers only their own USER template.
func (s *SiteService) GetDefaults(ctx context.Context, q *pb.GetSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	return s.Repo.GetDefaults(ctx, 0, q)
}
func (s *SiteService) UpdateDefaults(ctx context.Context, q *pb.UpdateSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateDefaults(ctx, 0, q)
}
func (s *SiteService) DeleteDefaults(ctx context.Context, q *pb.GetSiteDefaultsRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteDefaults(ctx, 0, q)
}
func (s *SiteService) ResolveDefaults(ctx context.Context, q *pb.ResolveSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	return s.Repo.ResolveDefaults(ctx, 0, q.GetUserPackageId())
}

func (s *MySiteService) GetDefaults(ctx context.Context, q *pb.GetSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.GetDefaults(ctx, owner, q)
}
func (s *MySiteService) UpdateDefaults(ctx context.Context, q *pb.UpdateSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateDefaults(ctx, owner, q)
}
func (s *MySiteService) DeleteDefaults(ctx context.Context, q *pb.GetSiteDefaultsRequest) (*emptypb.Empty, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteDefaults(ctx, owner, q)
}
func (s *MySiteService) ResolveDefaults(ctx context.Context, q *pb.ResolveSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ResolveDefaults(ctx, owner, q.GetUserPackageId())
}

// 批量修改 and 解析检测 / M6-05.
func (s *SiteService) BatchUpdate(ctx context.Context, q *pb.BatchUpdateSitesRequest) (*pb.BatchUpdateSitesResponse, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.BatchUpdate(ctx, 0, q)
}
func (s *SiteService) CheckDns(ctx context.Context, q *pb.CheckSiteDnsRequest) (*pb.CheckSiteDnsResponse, error) {
	return s.Repo.CheckDns(ctx, 0, q.GetId())
}
func (s *MySiteService) BatchUpdate(ctx context.Context, q *pb.BatchUpdateSitesRequest) (*pb.BatchUpdateSitesResponse, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.BatchUpdate(ctx, owner, q)
}
func (s *MySiteService) CheckDns(ctx context.Context, q *pb.CheckSiteDnsRequest) (*pb.CheckSiteDnsResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.CheckDns(ctx, owner, q.GetId())
}
