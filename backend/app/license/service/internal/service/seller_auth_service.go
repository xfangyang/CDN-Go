package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/authorizer"
	"context"
	"github.com/tx7do/go-utils/captcha"
	"google.golang.org/protobuf/types/known/emptypb"
	"time"
)

type SellerServices struct {
	Repo          biz.AdminRepository
	Auth          *biz.SellerAuth
	Licenses      *biz.LicenseAdmin
	Activations   biz.ActivationIssueRepository
	Now           func() time.Time
	CodeTTL       time.Duration
	Authorizer    *authorizer.Authorizer
	CaptchaClient *captcha.Captcha
	SyncAPIs      func(context.Context) error
	Report        func(error)
}

func (s *SellerServices) Error(err error) error { return (&ClientService{report: s.Report}).Error(err) }

type SellerAuthService struct{ S *SellerServices }

func (s *SellerAuthService) Captcha(ctx context.Context, _ *emptypb.Empty) (*pb.CaptchaResponse, error) {
	client, ok := ctx.Value(clientContextKey{}).(ClientContext)
	if !ok {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	if err := s.S.Auth.CaptchaBudget(ctx, client.SourceIP); err != nil {
		return nil, s.S.Error(err)
	}
	id, image, answer, err := s.S.CaptchaClient.Generate()
	if err != nil {
		return nil, s.S.Error(err)
	}
	if err = s.S.CaptchaClient.Save(ctx, id, answer); err != nil {
		return nil, s.S.Error(err)
	}
	return &pb.CaptchaResponse{Id: id, Image: image}, nil
}
func (s *SellerAuthService) Login(ctx context.Context, r *pb.SellerLoginRequest) (*pb.SellerLoginResponse, error) {
	c, ok := ctx.Value(clientContextKey{}).(ClientContext)
	if !ok {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Auth.Login(ctx, r, c.SourceIP)
	return out, s.S.Error(err)
}
func (s *SellerAuthService) Verify(ctx context.Context, r *pb.SellerVerifyRequest) (*pb.SellerLoginResponse, error) {
	c, ok := ctx.Value(clientContextKey{}).(ClientContext)
	if !ok {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Auth.Verify(ctx, r, c.SourceIP)
	return out, s.S.Error(err)
}
func (s *SellerAuthService) Me(ctx context.Context, _ *emptypb.Empty) (*pb.SellerProfile, error) {
	p, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Auth.Profile(ctx, p)
	return out, s.S.Error(err)
}
func (s *SellerAuthService) Logout(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	p, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.S.Auth.Logout(ctx, p); err != nil {
		return nil, s.S.Error(err)
	}
	return &emptypb.Empty{}, nil
}
func actor(ctx context.Context) (uint64, error) { p, err := auth.FromContext(ctx); return p.ID, err }

func (s *SellerServices) AuthRoles(ctx context.Context, id uint64) ([]string, []string, error) {
	return s.Auth.Roles(ctx, id)
}
