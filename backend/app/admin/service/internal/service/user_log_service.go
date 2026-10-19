package service

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type UserLogService struct {
	user.UnimplementedAccountLogServiceServer
	repo *data.SystemRepo
}

func NewUserLogService(repo *data.SystemRepo) *UserLogService { return &UserLogService{repo: repo} }
func (s *UserLogService) ListLogins(ctx context.Context, req *paging.PagingRequest) (*pb.ListAccountLogsResponse, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListAccountLogs(ctx, uid, req, true)
}
func (s *UserLogService) ListOperations(ctx context.Context, req *paging.PagingRequest) (*pb.ListAccountLogsResponse, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListAccountLogs(ctx, uid, req, false)
}
func (s *UserLogService) GetLogin(ctx context.Context, req *pb.GetAccountLogRequest) (*pb.AccountLog, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.GetAccountLog(ctx, uid, req.GetId(), true)
}
func (s *UserLogService) GetOperation(ctx context.Context, req *pb.GetAccountLogRequest) (*pb.AccountLog, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.GetAccountLog(ctx, uid, req.GetId(), false)
}
