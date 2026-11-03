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

type MonitorPointService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorPointServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorPointService(r *data.MonitorRepo) *MonitorPointService {
	return &MonitorPointService{Repo: r}
}
func (s *MonitorPointService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListMonitorPointsResponse, error) {
	return s.Repo.ListPoints(ctx, q)
}
func (s *MonitorPointService) Get(ctx context.Context, q *pb.GetMonitorPointRequest) (*pb.MonitorPoint, error) {
	return s.Repo.GetPoint(ctx, q.GetId())
}
func (s *MonitorPointService) Create(ctx context.Context, q *pb.CreateMonitorPointRequest) (*pb.MonitorPoint, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreatePoint(ctx, q)
}
func (s *MonitorPointService) Update(ctx context.Context, q *pb.UpdateMonitorPointRequest) (*pb.MonitorPoint, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdatePoint(ctx, q)
}
func (s *MonitorPointService) Delete(ctx context.Context, q *pb.DeleteMonitorPointRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeletePoint(ctx, q.GetId(), q.GetRevision()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}
func (s *MonitorPointService) PreviewInstallation(ctx context.Context, q *pb.GetMonitorPointRequest) (*pb.MonitorInstallation, error) {
	return s.Repo.PreviewInstallation(ctx, q.GetId())
}
func (s *MonitorPointService) Installation(ctx context.Context, q *pb.IssueMonitorInstallationRequest) (*pb.MonitorInstallation, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.IssueInstallation(ctx, q)
}

type MonitorGroupService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorGroupServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorGroupService(r *data.MonitorRepo) *MonitorGroupService {
	return &MonitorGroupService{Repo: r}
}
func (s *MonitorGroupService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListMonitorGroupsResponse, error) {
	return s.Repo.ListGroups(ctx, q)
}
func (s *MonitorGroupService) Get(ctx context.Context, q *pb.GetMonitorGroupRequest) (*pb.MonitorGroup, error) {
	return s.Repo.GetGroup(ctx, q.GetId())
}
func (s *MonitorGroupService) Create(ctx context.Context, q *pb.CreateMonitorGroupRequest) (*pb.MonitorGroup, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreateGroup(ctx, q)
}
func (s *MonitorGroupService) Update(ctx context.Context, q *pb.UpdateMonitorGroupRequest) (*pb.MonitorGroup, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateGroup(ctx, q)
}
func (s *MonitorGroupService) Delete(ctx context.Context, q *pb.DeleteMonitorGroupRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeleteGroup(ctx, q.GetId(), q.GetRevision()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}

type MonitorPolicyService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorPolicyServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorPolicyService(r *data.MonitorRepo) *MonitorPolicyService {
	return &MonitorPolicyService{Repo: r}
}
func (s *MonitorPolicyService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListMonitorPoliciesResponse, error) {
	return s.Repo.ListPolicies(ctx, q)
}
func (s *MonitorPolicyService) Get(ctx context.Context, q *pb.GetMonitorPolicyRequest) (*pb.MonitorPolicy, error) {
	return s.Repo.GetPolicy(ctx, q.GetId())
}
func (s *MonitorPolicyService) Create(ctx context.Context, q *pb.CreateMonitorPolicyRequest) (*pb.MonitorPolicy, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreatePolicy(ctx, q)
}
func (s *MonitorPolicyService) Update(ctx context.Context, q *pb.UpdateMonitorPolicyRequest) (*pb.MonitorPolicy, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdatePolicy(ctx, q)
}
func (s *MonitorPolicyService) Delete(ctx context.Context, q *pb.DeleteMonitorPolicyRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeletePolicy(ctx, q.GetId(), q.GetRevision()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}

type MonitorTargetService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorTargetServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorTargetService(r *data.MonitorRepo) *MonitorTargetService {
	return &MonitorTargetService{Repo: r}
}
func (s *MonitorTargetService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListMonitorTargetsResponse, error) {
	return s.Repo.ListTargets(ctx, q)
}
func (s *MonitorTargetService) Get(ctx context.Context, q *pb.GetMonitorTargetRequest) (*pb.MonitorTarget, error) {
	return s.Repo.GetTarget(ctx, q.GetId())
}

type MonitorSwitchLogService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorSwitchLogServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorSwitchLogService(r *data.MonitorRepo) *MonitorSwitchLogService {
	return &MonitorSwitchLogService{Repo: r}
}
func (s *MonitorSwitchLogService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListMonitorSwitchLogsResponse, error) {
	return s.Repo.ListSwitchLogs(ctx, q)
}
func (s *MonitorSwitchLogService) Get(ctx context.Context, q *pb.GetMonitorSwitchLogRequest) (*pb.MonitorSwitchLog, error) {
	return s.Repo.GetSwitchLog(ctx, q.GetId())
}

type MonitorSettingsService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorSettingsServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorSettingsService(r *data.MonitorRepo) *MonitorSettingsService {
	return &MonitorSettingsService{Repo: r}
}
func (s *MonitorSettingsService) Get(ctx context.Context, _ *emptypb.Empty) (*pb.MonitorSettings, error) {
	return s.Repo.GetSettings(ctx)
}
func (s *MonitorSettingsService) Update(ctx context.Context, q *pb.UpdateMonitorSettingsRequest) (*pb.MonitorSettings, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateSettings(ctx, q)
}

type MonitorBandwidthService struct {
	LicenseWriteGate
	admin.UnimplementedMonitorBandwidthServiceServer
	Repo *data.MonitorRepo
}

func NewMonitorBandwidthService(r *data.MonitorRepo) *MonitorBandwidthService {
	return &MonitorBandwidthService{Repo: r}
}
func (s *MonitorBandwidthService) Get(ctx context.Context, q *pb.GetMonitorBandwidthRequest) (*pb.MonitorBandwidth, error) {
	return s.Repo.GetBandwidth(ctx, q.GetNodeId())
}
func (s *MonitorBandwidthService) Update(ctx context.Context, q *pb.UpdateMonitorBandwidthRequest) (*pb.MonitorBandwidth, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateBandwidth(ctx, q)
}
