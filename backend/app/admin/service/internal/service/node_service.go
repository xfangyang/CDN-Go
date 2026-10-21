package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type NodeService struct {
	LicenseWriteGate
	admin.UnimplementedNodeServiceServer
	repo *data.NodeRepo
}

func NewNodeService(repo *data.NodeRepo) *NodeService { return &NodeService{repo: repo} }
func (s *NodeService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListNodesResponse, error) {
	return s.repo.List(ctx, req)
}
func (s *NodeService) Get(ctx context.Context, req *pb.GetNodeRequest) (*pb.Node, error) {
	return s.repo.Get(ctx, req.GetId())
}
func (s *NodeService) Update(ctx context.Context, req *pb.UpdateNodeRequest) (*pb.Node, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, req)
}
func (s *NodeService) AddIPs(ctx context.Context, req *pb.AddNodeIPsRequest) (*pb.Node, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.AddIPs(ctx, req)
}
func (s *NodeService) UpdateIP(ctx context.Context, req *pb.UpdateNodeIPRequest) (*pb.Node, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.UpdateIP(ctx, req)
}
func (s *NodeService) DeleteIP(ctx context.Context, req *pb.DeleteNodeIPRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.repo.DeleteIP(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
