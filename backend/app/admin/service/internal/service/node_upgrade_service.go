package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type NodeUpgradeService struct {
	LicenseWriteGate
	admin.UnimplementedNodeUpgradeServiceServer
	Repository biz.NodeUpgradeRepository
}

func (s *NodeUpgradeService) Create(ctx context.Context, q *pb.CreateNodeUpgradeRequest) (*pb.NodeUpgrade, error) {
	if q == nil {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	if e := biz.GuardBusiness(ctx, s.License); e != nil {
		return nil, e
	}
	if s.Repository == nil {
		return nil, biz.UpgradeError("NOT_READY")
	}
	return s.Repository.Create(ctx, q)
}
func (s *NodeUpgradeService) Get(ctx context.Context, q *pb.GetNodeUpgradeRequest) (*pb.NodeUpgrade, error) {
	if q == nil || !biz.ValidNodeID(q.Id) {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	if s.Repository == nil {
		return nil, biz.UpgradeError("NOT_READY")
	}
	return s.Repository.Get(ctx, q.Id)
}
func (s *NodeUpgradeService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListNodeUpgradesResponse, error) {
	if q == nil {
		return nil, biz.UpgradeError("INVALID_REQUEST")
	}
	if s.Repository == nil {
		return nil, biz.UpgradeError("NOT_READY")
	}
	return s.Repository.List(ctx, q)
}
