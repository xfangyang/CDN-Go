package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"strings"
)

type NodeService struct {
	LicenseWriteGate
	admin.UnimplementedNodeServiceServer
	repo      *data.NodeRepo
	Lifecycle *data.NodeLifecycleRepo
	Firewall  *data.NodeESFirewallRepo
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

// R-NODE-02/03: an accepted action returns a durable operation, not DNS completion.
func (s *NodeService) Action(ctx context.Context, req *pb.ActionNodeRequest) (*pb.NodeLifecycleOperation, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, biz.LifecycleError("INVALID_REQUEST")
	}
	if s.Lifecycle == nil {
		return nil, biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	input := biz.NodeLifecycleInput{NodeID: req.Id, Revision: req.Revision, Action: biz.NodeLifecycleAction(strings.TrimPrefix(req.Action.String(), "NODE_ACTION_")), AreaID: req.AreaId, OldNodeID: req.OldNodeId, OldRevision: req.OldRevision}
	if req.Type != pb.NodeType_NODE_TYPE_UNSPECIFIED {
		input.Type = strings.TrimPrefix(req.Type.String(), "NODE_TYPE_")
	}
	for _, mapping := range req.IpMappings {
		if mapping == nil {
			return nil, biz.LifecycleError("INVALID_MAPPING")
		}
		input.IPMappings = append(input.IPMappings, biz.NodeIPMapping{OldNodeIPID: mapping.OldNodeIpId, NewNodeIPID: mapping.NewNodeIpId})
	}
	op, err := s.Lifecycle.Start(ctx, input)
	if err != nil {
		return nil, err
	}
	return s.operationDTO(ctx, op)
}
func (s *NodeService) GetOperation(ctx context.Context, req *pb.GetNodeOperationRequest) (*pb.NodeLifecycleOperation, error) {
	if s.Lifecycle == nil {
		return nil, biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	if req == nil {
		return nil, biz.LifecycleError("INVALID_REQUEST")
	}
	op, err := s.Lifecycle.Get(ctx, req.NodeId)
	if err != nil {
		return nil, err
	}
	return s.operationDTO(ctx, op)
}
func (s *NodeService) Resume(ctx context.Context, req *pb.ResumeNodeOperationRequest) (*pb.NodeLifecycleOperation, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, biz.LifecycleError("INVALID_REQUEST")
	}
	if s.Lifecycle == nil {
		return nil, biz.LifecycleError("ADAPTER_UNAVAILABLE")
	}
	op, err := s.Lifecycle.Resume(ctx, req.NodeId, req.OperationId)
	if err != nil {
		return nil, err
	}
	return s.operationDTO(ctx, op)
}
func (s *NodeService) operationDTO(ctx context.Context, op *ent.NodeLifecycleOperation) (*pb.NodeLifecycleOperation, error) {
	dto := nodeOperationDTO(op)
	status, err := s.Lifecycle.TaskStatus(ctx, op)
	if err != nil {
		return nil, err
	}
	dto.TaskStatus = status
	if s.Firewall != nil {
		firewall, e := s.Firewall.State(ctx)
		if e != nil {
			return nil, e
		}
		dto.FirewallStatus = firewall.Status
	}
	return dto, nil
}
func nodeOperationDTO(op *ent.NodeLifecycleOperation) *pb.NodeLifecycleOperation {
	if op == nil {
		return &pb.NodeLifecycleOperation{}
	}
	d := &pb.NodeLifecycleOperation{Id: op.ID, NodeId: op.NodeID, OldNodeId: op.SourceNodeID, Action: pb.NodeAction(pb.NodeAction_value["NODE_ACTION_"+string(op.Action)]), Phase: op.Stage, Status: string(op.Status), LastError: op.LastError, DesiredVersion: op.ConfigVersion, TaskId: op.TaskID, FirewallStatus: "EXTERNALLY_MANAGED"}
	if op.CompletedAt != nil {
		d.CompletedAt = timestamppb.New(*op.CompletedAt)
	}
	return d
}
