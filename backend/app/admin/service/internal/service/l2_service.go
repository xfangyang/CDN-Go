package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type L2ConfigService struct {
	LicenseWriteGate
	admin.UnimplementedL2ConfigServiceServer
	Repo *data.L2Repo
}
type L2ConditionService struct {
	LicenseWriteGate
	admin.UnimplementedL2ConditionServiceServer
	Repo *data.L2Repo
}

func NewL2ConfigService(repo *data.L2Repo) *L2ConfigService { return &L2ConfigService{Repo: repo} }
func NewL2ConditionService(repo *data.L2Repo) *L2ConditionService {
	return &L2ConditionService{Repo: repo}
}
func (s *L2ConfigService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListL2ConfigsResponse, error) {
	return s.Repo.ListConfigs(ctx, q)
}
func (s *L2ConfigService) Get(ctx context.Context, q *pb.GetL2ConfigRequest) (*pb.L2Config, error) {
	return s.Repo.GetConfig(ctx, q.GetId())
}
func (s *L2ConfigService) Configuration(ctx context.Context, q *pb.GetL2ConfigRequest) (*pb.L2Configuration, error) {
	return s.Repo.Configuration(ctx, q.GetId())
}
func (s *L2ConfigService) Create(ctx context.Context, q *pb.CreateL2ConfigRequest) (*pb.L2Config, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreateConfig(ctx, q)
}
func (s *L2ConfigService) Update(ctx context.Context, q *pb.UpdateL2ConfigRequest) (*pb.L2Config, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateConfig(ctx, q)
}
func (s *L2ConfigService) SaveMembers(ctx context.Context, q *pb.SaveL2MembersRequest) (*pb.L2Configuration, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.SaveMembers(ctx, q)
}
func (s *L2ConfigService) Delete(ctx context.Context, q *pb.DeleteL2ConfigRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeleteConfig(ctx, q.GetId(), q.GetRevision()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}
func (s *L2ConditionService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListL2ConditionsResponse, error) {
	return s.Repo.ListConditions(ctx, q)
}
func (s *L2ConditionService) Get(ctx context.Context, q *pb.GetL2ConditionRequest) (*pb.L2Condition, error) {
	return s.Repo.GetCondition(ctx, q.GetId())
}
func (s *L2ConditionService) Create(ctx context.Context, q *pb.CreateL2ConditionRequest) (*pb.L2Condition, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreateCondition(ctx, q)
}
func (s *L2ConditionService) Update(ctx context.Context, q *pb.UpdateL2ConditionRequest) (*pb.L2Condition, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateCondition(ctx, q)
}
func (s *L2ConditionService) Delete(ctx context.Context, q *pb.DeleteL2ConditionRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeleteCondition(ctx, q.GetId(), q.GetRevision()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}
