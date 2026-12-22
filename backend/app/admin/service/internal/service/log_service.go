package service

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appjwt "cdn-go/pkg/jwt"
)

// M8-04/05 / §9.17: the log pages of both portals. Each checks the portal and the account first;
// taking lines away as a file needs its own permission. / R-STAT-08

func (s *CdnAdminPortalService) logViewer(ctx context.Context, download bool) (biz.OverviewViewer, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceAdmin)
	if err != nil {
		return biz.OverviewViewer{}, err
	}
	return s.SiteLogs.Viewer(access, true, download)
}

func (s *CdnAdminPortalService) ListLogs(ctx context.Context, req *pb.ListLogsRequest) (*pb.LogList, error) {
	viewer, err := s.logViewer(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.List(ctx, viewer, req)
}

func (s *CdnAdminPortalService) GetWafSummary(ctx context.Context, req *pb.WafSummaryRequest) (*pb.WafSummary, error) {
	viewer, err := s.logViewer(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.WafSummary(ctx, viewer, req)
}

func (s *CdnAdminPortalService) ListLogDownloads(ctx context.Context, req *pb.ListLogDownloadsRequest) (*pb.LogDownloadList, error) {
	viewer, err := s.logViewer(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.ListDownloads(ctx, viewer, req)
}

func (s *CdnAdminPortalService) CreateLogDownload(ctx context.Context, req *pb.CreateLogDownloadRequest) (*pb.LogDownload, error) {
	viewer, err := s.logViewer(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.CreateDownload(ctx, viewer, req)
}

func (s *CdnAdminPortalService) ReadLogDownload(ctx context.Context, req *pb.ReadLogDownloadRequest) (*pb.LogDownloadPiece, error) {
	viewer, err := s.logViewer(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.ReadDownload(ctx, viewer, req)
}

func (s *UserPortalService) logViewer(ctx context.Context, download bool) (biz.OverviewViewer, error) {
	noStore(ctx)
	access, err := s.identity.access(ctx, appjwt.AudienceUser)
	if err != nil {
		return biz.OverviewViewer{}, err
	}
	return s.SiteLogs.Viewer(access, false, download)
}

func (s *UserPortalService) ListLogs(ctx context.Context, req *pb.ListLogsRequest) (*pb.LogList, error) {
	viewer, err := s.logViewer(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.List(ctx, viewer, req)
}

func (s *UserPortalService) GetWafSummary(ctx context.Context, req *pb.WafSummaryRequest) (*pb.WafSummary, error) {
	viewer, err := s.logViewer(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.WafSummary(ctx, viewer, req)
}

func (s *UserPortalService) ListLogDownloads(ctx context.Context, req *pb.ListLogDownloadsRequest) (*pb.LogDownloadList, error) {
	viewer, err := s.logViewer(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.ListDownloads(ctx, viewer, req)
}

func (s *UserPortalService) CreateLogDownload(ctx context.Context, req *pb.CreateLogDownloadRequest) (*pb.LogDownload, error) {
	viewer, err := s.logViewer(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.CreateDownload(ctx, viewer, req)
}

func (s *UserPortalService) ReadLogDownload(ctx context.Context, req *pb.ReadLogDownloadRequest) (*pb.LogDownloadPiece, error) {
	viewer, err := s.logViewer(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.SiteLogs.Repository.ReadDownload(ctx, viewer, req)
}
