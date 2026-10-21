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
func (s *InstallTokenService) Releases(_ context.Context, _ *emptypb.Empty) (*pb.ListNodeReleasesResponse, error) {
	releases, err := s.usecase.Catalog.List()
	if err != nil {
		return nil, biz.NodeError("ARTIFACTS_UNAVAILABLE")
	}
	result := &pb.ListNodeReleasesResponse{Configured: s.usecase.Catalog.Configured(), Items: []*pb.NodeRelease{}}
	if !result.Configured {
		result.Reason = "NODE_ARTIFACTS_UNCONFIGURED"
	}
	for _, release := range releases {
		result.Items = append(result.Items, data.NodeReleaseDTO(release))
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
