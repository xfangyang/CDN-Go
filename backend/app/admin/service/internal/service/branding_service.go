package service

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data"

	"google.golang.org/protobuf/types/known/emptypb"
)

// BrandingService serves the product name and logo to both portals without sign-in.
type BrandingService struct{ repo *data.SystemRepo }

func NewBrandingService(repo *data.SystemRepo) *BrandingService { return &BrandingService{repo: repo} }

func (s *BrandingService) GetBranding(ctx context.Context, _ *emptypb.Empty) (*pb.Branding, error) {
	return s.repo.Branding(ctx)
}
