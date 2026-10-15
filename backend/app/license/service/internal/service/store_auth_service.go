package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type StoreAuthService struct{ S *StoreServices }

func (s *StoreAuthService) Verify(ctx context.Context, r *pb.StoreVerifyRequest) (*pb.StoreSession, error) {
	ip, err := sourceIP(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Auth.Verify(ctx, r, ip)
	return out, s.S.Error(err)
}
func (s *StoreAuthService) SendCode(ctx context.Context, r *pb.StoreEmailRequest) (*emptypb.Empty, error) {
	ip, err := sourceIP(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.S.Auth.SendCode(ctx, r, ip); err != nil {
		return nil, s.S.Error(err)
	}
	s.S.mailCommitted(ctx)
	return &emptypb.Empty{}, nil
}
func (s *StoreAuthService) Register(ctx context.Context, r *pb.StoreRegisterRequest) (*emptypb.Empty, error) {
	return s.register(ctx, r, false)
}
func (s *StoreAuthService) ResetPassword(ctx context.Context, r *pb.StoreRegisterRequest) (*emptypb.Empty, error) {
	return s.register(ctx, r, true)
}
func (s *StoreAuthService) register(ctx context.Context, r *pb.StoreRegisterRequest, reset bool) (*emptypb.Empty, error) {
	ip, err := sourceIP(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.S.Auth.Register(ctx, r, ip, reset); err != nil {
		return nil, s.S.Error(err)
	}
	return &emptypb.Empty{}, nil
}
func (s *StoreAuthService) Login(ctx context.Context, r *pb.StoreLoginRequest) (*pb.StoreSession, error) {
	ip, err := sourceIP(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Auth.Login(ctx, r, ip)
	return out, s.S.Error(err)
}
func (s *StoreAuthService) Me(ctx context.Context, _ *emptypb.Empty) (*pb.StoreAccount, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Auth.Profile(ctx, who.Identity)
	return out, s.S.Error(err)
}
func (s *StoreAuthService) Logout(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.S.Auth.Logout(ctx, who.Principal); err != nil {
		return nil, s.S.Error(err)
	}
	return &emptypb.Empty{}, nil
}
func (s *StoreAuthService) EnrollTOTP(ctx context.Context, _ *emptypb.Empty) (*pb.StoreEnrollment, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Auth.Enroll(ctx, who.Identity)
	return out, s.S.Error(err)
}
func (s *StoreAuthService) SetTOTP(ctx context.Context, r *pb.StoreTOTPRequest) (*emptypb.Empty, error) {
	who, err := storeIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.S.Auth.SetTOTP(ctx, who.Identity, r); err != nil {
		return nil, s.S.Error(err)
	}
	return &emptypb.Empty{}, nil
}
