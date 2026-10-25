package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type DNSAccountService struct {
	LicenseWriteGate
	admin.UnimplementedDNSAccountServiceServer
	Repo *data.DNSRepo
}

func NewDNSAccountService(r *data.DNSRepo) *DNSAccountService { return &DNSAccountService{Repo: r} }
func (s *DNSAccountService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListDNSAccountsResponse, error) {
	return s.Repo.ListAccounts(ctx, q)
}
func (s *DNSAccountService) Get(ctx context.Context, q *pb.GetDNSAccountRequest) (*pb.DNSAccount, error) {
	return s.Repo.GetAccount(ctx, q.GetId())
}
func (s *DNSAccountService) Create(ctx context.Context, q *pb.CreateDNSAccountRequest) (*pb.DNSAccount, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreateAccount(ctx, q)
}
func (s *DNSAccountService) Update(ctx context.Context, q *pb.UpdateDNSAccountRequest) (*pb.DNSAccount, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateAccount(ctx, q)
}
func (s *DNSAccountService) Delete(ctx context.Context, q *pb.GetDNSAccountRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeleteAccount(ctx, q.GetId()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}

type RootDomainService struct {
	LicenseWriteGate
	admin.UnimplementedRootDomainServiceServer
	Repo *data.DNSRepo
}

func NewRootDomainService(r *data.DNSRepo) *RootDomainService { return &RootDomainService{Repo: r} }
func (s *RootDomainService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListRootDomainsResponse, error) {
	return s.Repo.ListRoots(ctx, q)
}
func (s *RootDomainService) Get(ctx context.Context, q *pb.GetRootDomainRequest) (*pb.RootDomain, error) {
	return s.Repo.GetRoot(ctx, q.GetId())
}
func (s *RootDomainService) Create(ctx context.Context, q *pb.CreateRootDomainRequest) (*pb.RootDomain, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.CreateRoot(ctx, q)
}
func (s *RootDomainService) Update(ctx context.Context, q *pb.UpdateRootDomainRequest) (*pb.RootDomain, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.UpdateRoot(ctx, q)
}
func (s *RootDomainService) Delete(ctx context.Context, q *pb.GetRootDomainRequest) (*emptypb.Empty, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if e := s.Repo.DeleteRoot(ctx, q.GetId()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}

func (s *DNSAccountService) TestConnection(ctx context.Context, q *pb.GetDNSAccountRequest) (*emptypb.Empty, error) {
	if e := s.Repo.TestConnection(ctx, q.GetId()); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}

type DNSRecordService struct {
	LicenseWriteGate
	admin.UnimplementedDNSRecordServiceServer
	Repo *data.DNSRepo
}

func NewDNSRecordService(r *data.DNSRepo) *DNSRecordService { return &DNSRecordService{Repo: r} }
func (s *DNSRecordService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListDNSRecordsResponse, error) {
	return s.Repo.ListRecords(ctx, q)
}
func (s *DNSRecordService) Get(ctx context.Context, q *pb.GetDNSRecordRequest) (*pb.DNSRecordState, error) {
	return s.Repo.GetRecord(ctx, q.GetId())
}
func (s *DNSRecordService) PreviewOwnership(ctx context.Context, q *pb.PreviewDNSOwnershipRequest) (*pb.DNSOwnershipPreview, error) {
	return s.Repo.PreviewOwnership(ctx, q)
}
func (s *DNSRecordService) ConfirmOwnership(ctx context.Context, q *pb.ConfirmDNSOwnershipRequest) (*pb.DNSRecordState, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	actor, e := auth.FromContext(ctx)
	if e != nil {
		return nil, e
	}
	return s.Repo.ConfirmOwnership(ctx, q, actor.UserId)
}
