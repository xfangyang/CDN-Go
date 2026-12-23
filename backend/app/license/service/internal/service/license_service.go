package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type LicenseService struct{ S *SellerServices }

func (s *LicenseService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListLicenseResponse, error) {
	out, err := s.S.Repo.ListLicense(ctx, r)
	return out, s.S.Error(err)
}
func (s *LicenseService) Get(ctx context.Context, r *pb.GetLicenseRequest) (*pb.License, error) {
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.GetLicense(ctx, r.Id)
	return out, s.S.Error(err)
}
func (s *LicenseService) Create(ctx context.Context, r *pb.CreateLicenseRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Create(ctx, id, r)
	return out, s.S.Error(err)
}
func (s *LicenseService) Extend(ctx context.Context, r *pb.LicenseActionRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Action(ctx, id, "extend", r)
	return out, s.S.Error(err)
}
func (s *LicenseService) Suspend(ctx context.Context, r *pb.LicenseActionRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Action(ctx, id, "suspend", r)
	return out, s.S.Error(err)
}
func (s *LicenseService) Resume(ctx context.Context, r *pb.LicenseActionRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Action(ctx, id, "resume", r)
	return out, s.S.Error(err)
}
func (s *LicenseService) Revoke(ctx context.Context, r *pb.LicenseActionRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Action(ctx, id, "revoke", r)
	return out, s.S.Error(err)
}
func (s *LicenseService) SetNodeLimit(ctx context.Context, r *pb.LicenseActionRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Action(ctx, id, "node-limit", r)
	return out, s.S.Error(err)
}
func (s *LicenseService) Unbind(ctx context.Context, r *pb.LicenseActionRequest) (*pb.License, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Licenses.Action(ctx, id, "unbind", r)
	return out, s.S.Error(err)
}

// IssueActivationCode returns a new code once; it is never stored or logged.
func (s *LicenseService) IssueActivationCode(ctx context.Context, r *pb.LicenseActionRequest) (*pb.ClaimActivationResponse, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if s.S.Activations == nil || s.S.Now == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	out, err := biz.IssueActivation(ctx, s.S.Activations, id, r, s.S.Now().UTC(), s.S.CodeTTL)
	return out, s.S.Error(err)
}
