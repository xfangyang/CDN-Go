package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type DNSReconcileService struct {
	LicenseWriteGate
	admin.UnimplementedDNSReconcileServiceServer
	Repo *data.DNSRepo
}

func NewDNSReconcileService(r *data.DNSRepo) *DNSReconcileService {
	return &DNSReconcileService{Repo: r}
}
func (s *DNSReconcileService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListDNSReconcileResponse, error) {
	return s.Repo.ListReconcile(ctx, q)
}
func (s *DNSReconcileService) Errors(ctx context.Context, q *paging.PagingRequest) (*pb.ListDNSFailuresResponse, error) {
	return s.Repo.ListDNSFailures(ctx, q)
}
func (s *DNSReconcileService) Apply(ctx context.Context, q *pb.ApplyDNSReconcileRequest) (*pb.CdnSystemTask, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	actor, e := auth.FromContext(ctx)
	if e != nil {
		return nil, e
	}
	return s.Repo.ApplyReconcile(ctx, q, actor.UserId)
}
func (s *DNSReconcileService) Retry(ctx context.Context, q *pb.RetryDNSFailureRequest) (*pb.CdnSystemTask, error) {
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	return s.Repo.RetryDNSFailure(ctx, q)
}
