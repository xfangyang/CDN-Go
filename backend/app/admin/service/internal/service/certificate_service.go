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

// CertificateService is the admin portal's certificates. / 管理端证书。
type CertificateService struct {
	LicenseWriteGate
	admin.UnimplementedCertificateServiceServer
	Repo *data.CertificateRepo
}

func (s *CertificateService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListCertificatesResponse, error) {
	return s.Repo.List(ctx, 0, q)
}
func (s *CertificateService) Get(ctx context.Context, q *pb.GetCertificateRequest) (*pb.Certificate, error) {
	return s.Repo.Get(ctx, 0, q.GetId())
}
func (s *CertificateService) Create(ctx context.Context, q *pb.CreateCertificateRequest) (*pb.Certificate, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Create(ctx, 0, q.GetData())
}
func (s *CertificateService) Update(ctx context.Context, q *pb.UpdateCertificateRequest) (*pb.Certificate, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, 0, q)
}
func (s *CertificateService) Delete(ctx context.Context, q *pb.DeleteCertificateRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, 0, q.GetId(), q.GetRevision())
}

// MyCertificateService is the user portal; every call is scoped to the caller. / 用户端证书。
type MyCertificateService struct {
	LicenseWriteGate
	user.UnimplementedMyCertificateServiceServer
	Repo *data.CertificateRepo
}

func (s *MyCertificateService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListCertificatesResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, owner, q)
}
func (s *MyCertificateService) Get(ctx context.Context, q *pb.GetCertificateRequest) (*pb.Certificate, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Get(ctx, owner, q.GetId())
}
func (s *MyCertificateService) writer(ctx context.Context) (uint32, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return 0, err
	}
	return owner, biz.GuardBusiness(ctx, s.License)
}
func (s *MyCertificateService) Create(ctx context.Context, q *pb.CreateCertificateRequest) (*pb.Certificate, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	if q.GetData() != nil && q.GetData().UserId != nil && q.GetData().GetUserId() != uint64(owner) {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	return s.Repo.Create(ctx, owner, q.GetData())
}
func (s *MyCertificateService) Update(ctx context.Context, q *pb.UpdateCertificateRequest) (*pb.Certificate, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, owner, q)
}
func (s *MyCertificateService) Delete(ctx context.Context, q *pb.DeleteCertificateRequest) (*emptypb.Empty, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, owner, q.GetId(), q.GetRevision())
}

// Issue re-runs ACME issuance. / §13
func (s *CertificateService) Issue(ctx context.Context, q *pb.IssueCertificateRequest) (*pb.Certificate, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Issue(ctx, 0, q.GetId(), q.GetRevision())
}

// Issue re-runs ACME issuance for the caller's certificate. / §13
func (s *MyCertificateService) Issue(ctx context.Context, q *pb.IssueCertificateRequest) (*pb.Certificate, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Issue(ctx, owner, q.GetId(), q.GetRevision())
}

// ApplySiteCertificate is the admin portal's one-click certificate. / R-CERT-04
func (s *CertificateService) ApplySiteCertificate(ctx context.Context, q *pb.ApplySiteCertificateRequest) (*pb.Certificate, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.ApplySiteCertificate(ctx, 0, q)
}

// ApplySiteCertificate is the caller's one-click certificate. / R-CERT-04
func (s *MyCertificateService) ApplySiteCertificate(ctx context.Context, q *pb.ApplySiteCertificateRequest) (*pb.Certificate, error) {
	owner, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ApplySiteCertificate(ctx, owner, q)
}
