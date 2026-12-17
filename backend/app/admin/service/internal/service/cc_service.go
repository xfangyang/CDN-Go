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

// ccPortal is shared by both portals: scope 0 is the admin portal (system
// objects), otherwise the calling customer. Writes pass the license gate. / §9.12
type ccPortal struct {
	LicenseWriteGate
	Repo     *data.CcRepo
	customer bool
}

func (s *ccPortal) scope(ctx context.Context, write bool) (uint32, error) {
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

func (s *ccPortal) ListMatchers(ctx context.Context, q *pb.ListCcMatchersRequest) (*pb.ListCcMatchersResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListMatchers(ctx, owner, q)
}
func (s *ccPortal) CreateMatcher(ctx context.Context, q *pb.CreateCcMatcherRequest) (*pb.CcMatcher, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateMatcher(ctx, owner, q.GetData())
}
func (s *ccPortal) UpdateMatcher(ctx context.Context, q *pb.UpdateCcMatcherRequest) (*pb.CcMatcher, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateMatcher(ctx, owner, q)
}
func (s *ccPortal) DeleteMatcher(ctx context.Context, q *pb.DeleteCcObjectRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteMatcher(ctx, owner, q.GetId())
}
func (s *ccPortal) ListFilters(ctx context.Context, q *pb.ListCcFiltersRequest) (*pb.ListCcFiltersResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListFilters(ctx, owner, q)
}
func (s *ccPortal) CreateFilter(ctx context.Context, q *pb.CreateCcFilterRequest) (*pb.CcFilter, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateFilter(ctx, owner, q.GetData())
}
func (s *ccPortal) UpdateFilter(ctx context.Context, q *pb.UpdateCcFilterRequest) (*pb.CcFilter, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateFilter(ctx, owner, q)
}
func (s *ccPortal) DeleteFilter(ctx context.Context, q *pb.DeleteCcObjectRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteFilter(ctx, owner, q.GetId())
}
func (s *ccPortal) ListRuleGroups(ctx context.Context, q *pb.ListCcRuleGroupsRequest) (*pb.ListCcRuleGroupsResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListRuleGroups(ctx, owner, q)
}
func (s *ccPortal) CreateRuleGroup(ctx context.Context, q *pb.CreateCcRuleGroupRequest) (*pb.CcRuleGroup, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateRuleGroup(ctx, owner, q.GetData())
}
func (s *ccPortal) UpdateRuleGroup(ctx context.Context, q *pb.UpdateCcRuleGroupRequest) (*pb.CcRuleGroup, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateRuleGroup(ctx, owner, q)
}
func (s *ccPortal) DeleteRuleGroup(ctx context.Context, q *pb.DeleteCcObjectRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteRuleGroup(ctx, owner, q.GetId())
}

// CcService is the admin portal's CC 规则 (system level). / 管理端 CC 规则。
type CcService struct{ ccPortal }

// MyCcService is the user portal; every call is scoped to the caller. / 用户端 CC 规则。
type MyCcService struct{ ccPortal }

var (
	_ admin.CcServiceHTTPServer  = (*CcService)(nil)
	_ user.MyCcServiceHTTPServer = (*MyCcService)(nil)
)

func NewCcService(repo *data.CcRepo) *CcService {
	return &CcService{ccPortal{Repo: repo}}
}

func NewMyCcService(repo *data.CcRepo) *MyCcService {
	return &MyCcService{ccPortal{Repo: repo, customer: true}}
}
