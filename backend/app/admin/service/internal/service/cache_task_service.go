package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// CacheTaskService is the admin portal's purge/preload. / 管理端刷新预热。
type CacheTaskService struct {
	LicenseWriteGate
	admin.UnimplementedCacheTaskServiceServer
	Repo *data.CacheTaskRepo
}

func (s *CacheTaskService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListCacheTasksResponse, error) {
	return s.Repo.List(ctx, 0, q)
}
func (s *CacheTaskService) Create(ctx context.Context, q *pb.CreateCacheTaskRequest) (*pb.CacheTask, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.Create(ctx, 0, q)
}

// MyCacheTaskService is the user portal; every call is scoped to the caller. / 用户端刷新预热。
type MyCacheTaskService struct {
	LicenseWriteGate
	user.UnimplementedMyCacheTaskServiceServer
	Repo *data.CacheTaskRepo
}

func (s *MyCacheTaskService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListCacheTasksResponse, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, owner, q)
}
func (s *MyCacheTaskService) Create(ctx context.Context, q *pb.CreateCacheTaskRequest) (*pb.CacheTask, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	if err = biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	q.UserId = 0
	return s.Repo.Create(ctx, owner, q)
}
func (s *MyCacheTaskService) Quota(ctx context.Context, _ *pb.GetCacheQuotaRequest) (*pb.CacheQuota, error) {
	owner, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Quota(ctx, owner)
}
