package service

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appjwt "cdn-go/pkg/jwt"

	"google.golang.org/protobuf/types/known/emptypb"
)

// M8-06 / §9.1: the service overview's reads. Each checks the portal and the account first.

func (s *CdnAdminPortalService) viewer(ctx context.Context) (biz.OverviewViewer, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceAdmin)
	if err != nil {
		return biz.OverviewViewer{}, err
	}
	return s.Overview.AdminViewer(access)
}

func (s *CdnAdminPortalService) GetNetwork(ctx context.Context, req *pb.OverviewRangeRequest) (*pb.OverviewNetwork, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Network(ctx, viewer, req)
}

func (s *CdnAdminPortalService) GetTop(ctx context.Context, req *pb.OverviewTopRequest) (*pb.OverviewTop, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Top(ctx, viewer, req.GetDimension())
}

func (s *CdnAdminPortalService) GetSummary(ctx context.Context, _ *emptypb.Empty) (*pb.OverviewSummary, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Summary(ctx, viewer)
}

func (s *CdnAdminPortalService) GetOperations(ctx context.Context, req *pb.OverviewOperationsRequest) (*pb.OverviewOperations, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Operations(ctx, viewer, req.GetRange())
}

func (s *UserPortalService) viewer(ctx context.Context) (biz.OverviewViewer, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceUser)
	if err != nil {
		return biz.OverviewViewer{}, err
	}
	return s.Overview.UserViewer(access)
}

func (s *UserPortalService) GetNetwork(ctx context.Context, req *pb.OverviewRangeRequest) (*pb.OverviewNetwork, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Network(ctx, viewer, req)
}

func (s *UserPortalService) GetTop(ctx context.Context, req *pb.OverviewTopRequest) (*pb.OverviewTop, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Top(ctx, viewer, req.GetDimension())
}

func (s *UserPortalService) GetSummary(ctx context.Context, _ *emptypb.Empty) (*pb.OverviewSummary, error) {
	viewer, err := s.viewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Overview.Repository.Summary(ctx, viewer)
}
