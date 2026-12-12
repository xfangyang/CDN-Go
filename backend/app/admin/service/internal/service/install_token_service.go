package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/middleware/auth"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type InstallTokenService struct {
	LicenseWriteGate
	admin.UnimplementedInstallTokenServiceServer
	repo    *data.InstallTokenRepo
	usecase *biz.InstallTokenUsecase
}

func NewInstallTokenService(repo *data.InstallTokenRepo, usecase *biz.InstallTokenUsecase) *InstallTokenService {
	return &InstallTokenService{repo: repo, usecase: usecase}
}
func (s *InstallTokenService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListInstallTokensResponse, error) {
	return s.repo.List(ctx, req)
}
func (s *InstallTokenService) Get(ctx context.Context, req *pb.GetInstallTokenRequest) (*pb.InstallToken, error) {
	return s.repo.Get(ctx, req.GetId())
}
func (s *InstallTokenService) Releases(ctx context.Context, _ *emptypb.Empty) (*pb.ListNodeReleasesResponse, error) {
	noStore(ctx)
	releases, err := s.usecase.Catalog.List()
	if err != nil {
		return nil, biz.NodeError("ARTIFACTS_UNAVAILABLE")
	}
	bootstrap, reason := s.usecase.Installation()
	result := &pb.ListNodeReleasesResponse{Configured: s.usecase.Catalog.Configured(), Items: []*pb.NodeRelease{}, Bootstrap: bootstrap, Reason: reason}
	if !result.Configured {
		result.Reason = "NODE_ARTIFACTS_UNCONFIGURED"
	} else if len(releases) == 0 {
		result.Reason = "NODE_RELEASES_EMPTY"
	}
	for _, release := range releases {
		result.Items = append(result.Items, data.NodeReleaseDTO(release))
	}
	result.InstallationReady = result.Reason == "" && result.Bootstrap != nil && len(result.Items) > 0
	if !result.InstallationReady {
		result.Bootstrap = nil
	}
	return result, nil
}
func (s *InstallTokenService) Issue(ctx context.Context, req *pb.IssueInstallTokenRequest) (*pb.IssueInstallTokenResponse, error) {
	noStore(ctx)
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.usecase.Issue(ctx, uint64(actor.UserId), req)
}
