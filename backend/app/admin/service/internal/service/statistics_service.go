package service

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appjwt "cdn-go/pkg/jwt"
)

// M8-02..04 / §9.17: the statistics pages' reads. Each checks the portal and the account first.

func (s *CdnAdminPortalService) statisticsViewer(ctx context.Context) (biz.OverviewViewer, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceAdmin)
	if err != nil {
		return biz.OverviewViewer{}, err
	}
	return s.Statistics.AdminViewer(access)
}

func (s *CdnAdminPortalService) GetTrafficSeries(ctx context.Context, req *pb.TrafficSeriesRequest) (*pb.TrafficSeries, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.Traffic(ctx, viewer, req)
}

func (s *CdnAdminPortalService) GetSiteRanking(ctx context.Context, req *pb.SiteRankingRequest) (*pb.SiteRanking, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.SiteRanking(ctx, viewer, req)
}

func (s *CdnAdminPortalService) GetPortSeries(ctx context.Context, req *pb.PortSeriesRequest) (*pb.PortSeries, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.Ports(ctx, viewer, req)
}

func (s *CdnAdminPortalService) GetPortRanking(ctx context.Context, req *pb.PortRankingRequest) (*pb.PortRanking, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.PortRanking(ctx, viewer, req)
}

func (s *UserPortalService) statisticsViewer(ctx context.Context) (biz.OverviewViewer, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceUser)
	if err != nil {
		return biz.OverviewViewer{}, err
	}
	return s.Statistics.UserViewer(access)
}

func (s *UserPortalService) GetTrafficSeries(ctx context.Context, req *pb.TrafficSeriesRequest) (*pb.TrafficSeries, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.Traffic(ctx, viewer, req)
}

func (s *UserPortalService) GetSiteRanking(ctx context.Context, req *pb.SiteRankingRequest) (*pb.SiteRanking, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.SiteRanking(ctx, viewer, req)
}

func (s *UserPortalService) GetPortSeries(ctx context.Context, req *pb.PortSeriesRequest) (*pb.PortSeries, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.Ports(ctx, viewer, req)
}

func (s *UserPortalService) GetPortRanking(ctx context.Context, req *pb.PortRankingRequest) (*pb.PortRanking, error) {
	viewer, err := s.statisticsViewer(ctx)
	if err != nil {
		return nil, err
	}
	return s.Statistics.Repository.PortRanking(ctx, viewer, req)
}
