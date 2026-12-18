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

// wafPortal is shared by both portals: scope 0 is the admin portal (global libraries), otherwise
// the calling customer. Writes pass the license gate. / §9.14
type wafPortal struct {
	LicenseWriteGate
	Repo     *data.WafRepo
	customer bool
}

func (s *wafPortal) scope(ctx context.Context, write bool) (uint32, error) {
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

func (s *wafPortal) List(ctx context.Context, q *pb.ListWafLibrariesRequest) (*pb.ListWafLibrariesResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, owner, q)
}
func (s *wafPortal) Get(ctx context.Context, q *pb.GetWafLibraryRequest) (*pb.WafLibrary, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.Get(ctx, owner, q.GetId())
}
func (s *wafPortal) Create(ctx context.Context, q *pb.CreateWafLibraryRequest) (*pb.WafLibrary, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.Create(ctx, owner, q.GetData())
}
func (s *wafPortal) Update(ctx context.Context, q *pb.UpdateWafLibraryRequest) (*pb.WafLibrary, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, owner, q)
}
func (s *wafPortal) Delete(ctx context.Context, q *pb.DeleteWafLibraryRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, owner, q.GetId())
}

// WafService is the admin portal's WAF rule libraries (global level). / 管理端 WAF 规则库。
type WafService struct{ wafPortal }

// MyWafService is the user portal; every call is scoped to the caller. / 用户端 WAF 规则库。
type MyWafService struct{ wafPortal }

// SyncNow fetches the subscription of a global library at once. / 立即更新订阅
func (s *WafService) SyncNow(ctx context.Context, q *pb.SyncWafLibraryRequest) (*pb.WafLibrary, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.SyncNow(ctx, owner, q.GetId())
}

var (
	_ admin.WafServiceHTTPServer  = (*WafService)(nil)
	_ user.MyWafServiceHTTPServer = (*MyWafService)(nil)
)

func NewWafService(repo *data.WafRepo) *WafService {
	return &WafService{wafPortal{Repo: repo}}
}

func NewMyWafService(repo *data.WafRepo) *MyWafService {
	return &MyWafService{wafPortal{Repo: repo, customer: true}}
}
