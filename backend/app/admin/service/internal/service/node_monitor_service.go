package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type NodeMonitorService struct {
	admin.UnimplementedNodeMonitorServiceServer
	Repo *data.NodeMonitorRepo
}

func (s *NodeMonitorService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListNodeMonitorResponse, error) {
	return s.Repo.List(ctx, req)
}
func (s *NodeMonitorService) Metrics(ctx context.Context, req *pb.NodeMonitorMetricsRequest) (*pb.NodeMonitorMetricsResponse, error) {
	return s.Repo.Metrics(ctx, req)
}
