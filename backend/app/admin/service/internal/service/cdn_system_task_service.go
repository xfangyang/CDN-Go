package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type CdnSystemTaskService struct {
	admin.UnimplementedCdnSystemTaskServiceServer
	repo *data.SystemRepo
}

func NewCdnSystemTaskService(repo *data.SystemRepo) *CdnSystemTaskService {
	return &CdnSystemTaskService{repo: repo}
}
func (s *CdnSystemTaskService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListSystemTasksResponse, error) {
	return s.repo.ListSystemTasks(ctx, req)
}
func (s *CdnSystemTaskService) Get(ctx context.Context, req *pb.GetSystemTaskRequest) (*pb.CdnSystemTask, error) {
	return s.repo.GetSystemTask(ctx, req.GetId())
}
func (s *CdnSystemTaskService) Cancel(ctx context.Context, req *pb.CancelSystemTaskRequest) (*pb.CdnSystemTask, error) {
	return s.repo.CancelTask(ctx, req)
}
