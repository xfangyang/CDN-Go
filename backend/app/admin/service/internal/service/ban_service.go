package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"
)

// BanService is the admin portal's 拉黑日志: every site's bans, and unblocking. / M7-07
type BanService struct {
	LicenseWriteGate
	admin.UnimplementedBanServiceServer
	Repo *data.BanRepo
}

func (s *BanService) List(ctx context.Context, q *pb.ListBansRequest) (*pb.ListBansResponse, error) {
	return s.Repo.List(ctx, 0, q)
}
func (s *BanService) Unblock(ctx context.Context, q *pb.UnblockRequest) (*pb.UnblockTask, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Unblock(ctx, 0, uint64(operator.UserId), q)
}
func (s *BanService) Stats(ctx context.Context, q *pb.BanStatsRequest) (*pb.BanStats, error) {
	return s.Repo.Stats(ctx, 0, q)
}

// MyBanService is the user portal; every call is scoped to the caller's own sites. / 用户端拉黑日志
type MyBanService struct {
	LicenseWriteGate
	user.UnimplementedMyBanServiceServer
	Repo *data.BanRepo
}

func (s *MyBanService) List(ctx context.Context, q *pb.ListBansRequest) (*pb.ListBansResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, uint64(owner), q)
}
func (s *MyBanService) Unblock(ctx context.Context, q *pb.UnblockRequest) (*pb.UnblockTask, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	if err = biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Unblock(ctx, uint64(owner), uint64(owner), q)
}
func (s *MyBanService) Stats(ctx context.Context, q *pb.BanStatsRequest) (*pb.BanStats, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Stats(ctx, uint64(owner), q)
}
