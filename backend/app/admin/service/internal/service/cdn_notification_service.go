package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type CdnNotificationService struct {
	admin.UnimplementedNotificationTaskServiceServer
	repo *data.SystemRepo
}

func NewCdnNotificationService(repo *data.SystemRepo) *CdnNotificationService {
	return &CdnNotificationService{repo: repo}
}
func (s *CdnNotificationService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListNotificationTasksResponse, error) {
	return s.repo.ListNotificationTasks(ctx, req)
}
func (s *CdnNotificationService) Get(ctx context.Context, req *pb.GetNotificationTaskRequest) (*pb.CdnNotificationTask, error) {
	return s.repo.GetNotificationTask(ctx, req.GetId())
}
