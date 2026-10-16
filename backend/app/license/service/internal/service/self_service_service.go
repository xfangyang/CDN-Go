package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/middleware/idempotency"
	"context"
)

type SelfService struct{ S *StoreServices }

func (s *SelfService) identity(ctx context.Context) (biz.StoreIdentity, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return biz.StoreIdentity{}, err
	}
	if s.S.SelfService == nil {
		return biz.StoreIdentity{}, biz.AdminError("UNAVAILABLE")
	}
	return who.Identity, nil
}
func (s *SelfService) GetBinding(ctx context.Context, r *pb.GetSelfServiceRequest) (*pb.SelfServiceBinding, error) {
	who, err := s.identity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.SelfService.GetBinding(ctx, who, r)
	return out, s.S.Error(err)
}
func (s *SelfService) ChangeIP(ctx context.Context, r *pb.ChangeLicenseIPRequest) (*pb.SelfServiceBinding, error) {
	who, err := s.identity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.SelfService.ChangeIP(ctx, who, idempotency.Key(ctx), r)
	return out, s.S.Error(err)
}
func (s *SelfService) ClearMachine(ctx context.Context, r *pb.GetSelfServiceRequest) (*pb.SelfServiceBinding, error) {
	who, err := s.identity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.SelfService.ClearMachine(ctx, who, idempotency.Key(ctx), r)
	return out, s.S.Error(err)
}
