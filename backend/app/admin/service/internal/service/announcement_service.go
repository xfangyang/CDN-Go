package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type CdnAnnouncementService struct {
	LicenseWriteGate
	admin.UnimplementedAnnouncementServiceServer
	repo *data.SystemRepo
}

func NewCdnAnnouncementService(repo *data.SystemRepo) *CdnAnnouncementService {
	return &CdnAnnouncementService{repo: repo}
}
func (s *CdnAnnouncementService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListAnnouncementsResponse, error) {
	return s.repo.ListAnnouncements(ctx, req, false)
}
func (s *CdnAnnouncementService) Get(ctx context.Context, req *pb.GetAnnouncementRequest) (*pb.CdnAnnouncement, error) {
	return s.repo.GetAnnouncement(ctx, req.GetId(), false)
}
func (s *CdnAnnouncementService) Create(ctx context.Context, req *pb.CreateAnnouncementRequest) (*pb.CdnAnnouncement, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.CreateAnnouncement(ctx, req)
}
func (s *CdnAnnouncementService) Update(ctx context.Context, req *pb.UpdateAnnouncementRequest) (*pb.CdnAnnouncement, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.repo.UpdateAnnouncement(ctx, req)
}

type UserAnnouncementService struct {
	user.UnimplementedAnnouncementServiceServer
	repo *data.SystemRepo
}

func NewUserAnnouncementService(repo *data.SystemRepo) *UserAnnouncementService {
	return &UserAnnouncementService{repo: repo}
}
func (s *UserAnnouncementService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListAnnouncementsResponse, error) {
	if _, err := customerOperator(ctx); err != nil {
		return nil, err
	}
	return s.repo.ListAnnouncements(ctx, req, true)
}
func (s *UserAnnouncementService) Get(ctx context.Context, req *pb.GetAnnouncementRequest) (*pb.CdnAnnouncement, error) {
	if _, err := customerOperator(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetAnnouncement(ctx, req.GetId(), true)
}
